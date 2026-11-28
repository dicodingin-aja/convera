package server

// Uji pendaftaran dengan OTP, hapus akun oleh admin, dan blokir email (API customer + API admin sungguhan).

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"testing"
)

// anon adalah klien tanpa sesi dengan IP sendiri.
func anon(t *testing.T, h http.Handler) *customer {
	t.Helper()
	ipSeq.Lock()
	ipSeq.n++
	n := ipSeq.n
	ipSeq.Unlock()
	return &customer{t: t, h: h, ip: "10.30." + itoa(n/250) + "." + itoa(n%250+1), cookies: map[string]string{}}
}

func regBody(username, email string) map[string]any {
	return map[string]any{"username": username, "name": "Nama " + username, "email": email, "phone": "081234567890", "password": "rahasia-123"}
}

func TestRegisterOTP_AccountOnlyAfterCode(t *testing.T) {
	s, h := newIntegrationServer(t)
	db := s.DB
	box := captureMail(s)
	a := anon(t, h)

	expectOTP(t, a.call("POST", "/api/v1/auth/register", "", regBody("budi", "Budi@Contoh.test")))
	code := box.code(t, "budi@contoh.test")
	if n := countSQL(t, db, `SELECT count(*) FROM users`); n != 0 {
		t.Fatalf("akun sudah dibuat sebelum OTP: %d", n)
	}
	if a.cookies[sessionCookie] != "" {
		t.Fatal("sesi sudah dibuat sebelum OTP")
	}
	if w := a.call("GET", "/api/v1/auth/session", "", nil); w.Code != http.StatusUnauthorized {
		t.Fatalf("sesi sebelum OTP: %d; want 401", w.Code)
	}
	wrong := "000000"
	if code == wrong {
		wrong = "111111"
	}
	if w := a.verify(wrong); w.Code != http.StatusUnprocessableEntity || errCode(t, w) != "otp_invalid" {
		t.Fatalf("kode salah: %d %s", w.Code, w.Body)
	}
	// Tanpa cookie pendaftaran, kode benar tidak berguna.
	stranger := anon(t, h)
	stranger.cookies[csrfCookie] = "x"
	if w := stranger.verify(code); w.Code != http.StatusGone {
		t.Fatalf("kode benar tanpa cookie pendaftaran: %d; want 410", w.Code)
	}
	// Orang lain mendaftar memakai email yang sama tidak menimpa pendaftaran ini.
	intruder := anon(t, h)
	expectOTP(t, intruder.call("POST", "/api/v1/auth/register", "", regBody("penyusup", "budi@contoh.test")))
	intruderCode := box.code(t, "budi@contoh.test")
	if intruderCode != code {
		if w := a.verify(intruderCode); w.Code != http.StatusUnprocessableEntity {
			t.Fatalf("kode milik pendaftaran lain: %d; want 422", w.Code)
		}
	}
	// Kirim ulang: kode baru berlaku.
	if w := a.call("POST", "/api/v1/auth/otp/resend", "", nil); w.Code != http.StatusOK {
		t.Fatalf("kirim ulang: %d %s", w.Code, w.Body)
	}
	fresh := box.code(t, "budi@contoh.test")
	w := a.verify(fresh)
	if w.Code != http.StatusCreated || a.cookies[sessionCookie] == "" {
		t.Fatalf("verifikasi: %d %s; want 201 + sesi", w.Code, w.Body)
	}
	if w := a.call("GET", "/api/v1/auth/session", "", nil); w.Code != http.StatusOK {
		t.Fatalf("sesi setelah verifikasi: %d", w.Code)
	}
	if n := countSQL(t, db, `SELECT count(*) FROM users WHERE username = 'budi' AND status = 'active'`); n != 1 {
		t.Fatalf("akun aktif = %d; want 1", n)
	}
	if w := intruder.verify(intruderCode); w.Code != http.StatusConflict || errCode(t, w) != "email_taken" {
		t.Fatalf("pendaftaran lain setelah email dipakai: %d %s; want 409", w.Code, w.Body)
	}
	if w := anon(t, h).call("POST", "/api/v1/auth/login", "", map[string]any{"username": "budi", "password": "rahasia-123"}); w.Code != http.StatusOK {
		t.Fatalf("login setelah daftar: %d %s", w.Code, w.Body)
	}
}

func TestRegisterOTP_LimitsAndFailures(t *testing.T) {
	s, h := newIntegrationServer(t)
	db := s.DB
	box := captureMail(s)

	// Lima tebakan salah mematikan kode, walau tebakan keenam benar.
	a := anon(t, h)
	expectOTP(t, a.call("POST", "/api/v1/auth/register", "", regBody("tebak", "tebak@contoh.test")))
	code := box.code(t, "tebak@contoh.test")
	wrong := "000000"
	if code == wrong {
		wrong = "111111"
	}
	for i := 0; i < otpMaxAttempts; i++ {
		if w := a.verify(wrong); w.Code != http.StatusUnprocessableEntity {
			t.Fatalf("tebakan %d: %d %s", i+1, w.Code, w.Body)
		}
	}
	if w := a.verify(code); errCode(t, w) != "otp_max_attempts" {
		t.Fatalf("kode benar setelah 5 salah: %d %s", w.Code, w.Body)
	}

	// Kedaluwarsa; pendaftaran lebih dari 1 jam tidak bisa dipakai lagi.
	b := anon(t, h)
	expectOTP(t, b.call("POST", "/api/v1/auth/register", "", regBody("lambat", "lambat@contoh.test")))
	execSQL(t, db, `UPDATE pending_registrations SET expires_at = now() - interval '1 second' WHERE email = 'lambat@contoh.test'`)
	if w := b.verify(box.code(t, "lambat@contoh.test")); errCode(t, w) != "otp_expired" {
		t.Fatalf("kode kedaluwarsa: %d %s", w.Code, w.Body)
	}
	execSQL(t, db, `UPDATE pending_registrations SET created_at = now() - interval '2 hours' WHERE email = 'lambat@contoh.test'`)
	if w := b.call("POST", "/api/v1/auth/otp/resend", "", nil); w.Code != http.StatusGone {
		t.Fatalf("kirim ulang pendaftaran lama: %d; want 410", w.Code)
	}

	// Batas email per alamat.
	for i := 0; i < 5; i++ {
		expectOTP(t, anon(t, h).call("POST", "/api/v1/auth/register", "", regBody("banjir", "banjir@contoh.test")))
	}
	if w := anon(t, h).call("POST", "/api/v1/auth/register", "", regBody("banjir", "banjir@contoh.test")); w.Code != http.StatusTooManyRequests {
		t.Fatalf("email ke-6: %d %s; want 429", w.Code, w.Body)
	}

	// Email gagal terkirim: tidak ada yang tersimpan.
	box.fail = errors.New("smtp mati")
	if w := anon(t, h).call("POST", "/api/v1/auth/register", "", regBody("gagal", "gagal@contoh.test")); w.Code != http.StatusBadGateway || errCode(t, w) != "email_failed" {
		t.Fatalf("email gagal: %d %s; want 502", w.Code, w.Body)
	}
	if n := countSQL(t, db, `SELECT count(*) FROM pending_registrations WHERE email = 'gagal@contoh.test'`); n != 0 {
		t.Fatal("pendaftaran gagal masih tersimpan")
	}
	box.fail = nil

	// Akun 'pending' sisa versi sebelumnya digantikan setelah pemilik email lolos OTP.
	execSQL(t, db, `INSERT INTO users (username, email, password_hash, name, status) VALUES ('lama', 'lama@contoh.test', '!', 'Lama', 'pending')`)
	old := anon(t, h)
	expectOTP(t, old.call("POST", "/api/v1/auth/register", "", regBody("lama", "lama@contoh.test")))
	if w := old.verify(box.code(t, "lama@contoh.test")); w.Code != http.StatusCreated {
		t.Fatalf("daftar ulang akun pending lama: %d %s", w.Code, w.Body)
	}
	if n := countSQL(t, db, `SELECT count(*) FROM users WHERE email = 'lama@contoh.test'`); n != 1 {
		t.Fatalf("akun untuk email lama = %d; want 1", n)
	}
}

// workspaceRows menghitung baris di semua tabel yang punya kolom workspace_id, sehingga tabel baru di masa depan
// ikut diperiksa.
func workspaceRows(t *testing.T, s *Server, workspaceID string) map[string]int {
	t.Helper()
	rows, err := s.DB.Query(context.Background(), `SELECT c.table_name::text FROM information_schema.columns c
		JOIN information_schema.tables tb ON tb.table_schema = c.table_schema AND tb.table_name = c.table_name AND tb.table_type = 'BASE TABLE'
		WHERE c.table_schema = 'public' AND c.column_name = 'workspace_id'`)
	if err != nil {
		t.Fatal(err)
	}
	var tables []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			t.Fatal(err)
		}
		tables = append(tables, n)
	}
	rows.Close()
	out := map[string]int{}
	for _, tb := range tables {
		if n := countSQL(t, s.DB, `SELECT count(*) FROM `+tb+` WHERE workspace_id::text = $1`, workspaceID); n > 0 {
			out[tb] = n
		}
	}
	return out
}

func userID(t *testing.T, s *Server, username string) (id string) {
	t.Helper()
	if err := s.DB.QueryRow(context.Background(), `SELECT id::text FROM users WHERE username = $1`, username).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

// fill mengisi workspace dengan data operasional lewat API customer.
func fill(t *testing.T, c *customer, h http.Handler, ws createdWS, msgID string) {
	t.Helper()
	for _, r := range []struct {
		method, path string
		body         any
	}{
		{"PUT", "/api/v1/connections/meta", map[string]any{"mode": "qr", "pixel_id": "123456789", "access_token": "EAAtokenrahasia"}},
		{"POST", "/api/v1/event-rules", map[string]any{"name": "Beli", "who": "customer", "keywords": []string{"transfer"}, "event_name": "Purchase", "value_mode": "parse"}},
		{"POST", "/api/v1/api-keys", map[string]any{"label": "CRM"}},
	} {
		if w := c.call(r.method, r.path, ws.Slug, r.body); w.Code >= 300 {
			t.Fatalf("%s %s: %d %s", r.method, r.path, w.Code, w.Body)
		}
	}
	if w := qrMessageIn(t, h, ws.ID, msgID, "628123450001", "sudah transfer 150rb", map[string]any{"ad_id": "111", "click_id": "clid-" + msgID}); w.Code != http.StatusOK {
		t.Fatalf("pesan masuk: %d %s", w.Code, w.Body)
	}
}

func TestAdminDeleteUser_RemovesEverythingButMoney(t *testing.T) {
	s, h := newIntegrationServer(t)
	db := s.DB
	adm := adminClient(t, s)

	execSQL(t, db, `INSERT INTO feature_flags (key, enabled) VALUES ('qr', true) ON CONFLICT (key) DO UPDATE SET enabled = true`)
	victim := newCustomer(t, h, "korban")
	other := newCustomer(t, h, "lain")
	paidWS := victim.createWS("Bisnis Berbayar")
	proof, billed := proofResult(t, victim.uploadProof(paidWS.Slug))
	if w := adm.approve(t, db, proof, 1, billed); w.Code != http.StatusOK {
		t.Fatalf("approve: %d %s", w.Code, w.Body)
	}
	fill(t, victim, h, paidWS, "m1")
	unpaidWS := victim.createWS("Bisnis Belum Bayar")
	if w := victim.uploadProof(unpaidWS.Slug); w.Code != http.StatusCreated {
		t.Fatalf("bukti kedua: %d %s", w.Code, w.Body)
	}
	otherWS := other.createWS("Bisnis Lain")
	fill(t, other, h, otherWS, "m2")
	otherBefore := workspaceRows(t, s, otherWS.ID)
	filesBefore, _ := filepath.Glob(filepath.Join(s.Cfg.UploadDir, "*"))
	if len(filesBefore) != 2 {
		t.Fatalf("berkas bukti = %d; want 2", len(filesBefore))
	}
	if before := workspaceRows(t, s, paidWS.ID); before["leads"] == 0 || before["events"] == 0 || before["lead_messages"] == 0 {
		t.Fatalf("data uji kurang lengkap: %v", before)
	}
	id := userID(t, s, "korban")

	// Daftar akun menampilkan akun tanpa bisnis juga.
	newCustomer(t, h, "kosong")
	if w := adm.call("GET", "/api/admin/v1/users?q=kosong", "", nil); w.Code != http.StatusOK || countData(t, w) != 1 {
		t.Fatalf("daftar akun: %d %s", w.Code, w.Body)
	}

	if w := adm.call("POST", "/api/admin/v1/users/"+id+"/delete", "", map[string]any{"confirm": "salah"}); w.Code != http.StatusUnprocessableEntity {
		t.Fatalf("konfirmasi salah: %d; want 422", w.Code)
	}
	if w := adm.call("POST", "/api/admin/v1/users/"+id+"/delete", "", map[string]any{"confirm": "korban"}); w.Code != http.StatusOK {
		t.Fatalf("hapus: %d %s", w.Code, w.Body)
	}

	// Bisnis tanpa pembayaran hilang total; yang pernah bayar hanya menyisakan pembayaran dan jejak admin tanpa rincian.
	if left := workspaceRows(t, s, unpaidWS.ID); len(left) != 0 {
		t.Fatalf("sisa data bisnis belum bayar: %v", left)
	}
	if n := countSQL(t, db, `SELECT count(*) FROM workspaces WHERE id::text = $1`, unpaidWS.ID); n != 0 {
		t.Fatal("bisnis belum bayar masih ada")
	}
	left := workspaceRows(t, s, paidWS.ID)
	for tb := range left {
		if tb != "payments" && tb != "audit_logs" {
			t.Errorf("sisa data di tabel %s: %v", tb, left)
		}
	}
	if left["payments"] != 1 {
		t.Fatalf("pembayaran harus tetap ada: %v", left)
	}
	if n := countSQL(t, db, `SELECT count(*) FROM audit_logs WHERE workspace_id::text = $1 AND (detail <> '{}' OR actor_type <> 'admin')`, paidWS.ID); n != 0 {
		t.Fatalf("jejak aktivitas masih memuat rincian: %d", n)
	}
	if n := countSQL(t, db, `SELECT count(*) FROM workspaces WHERE id::text = $1 AND name = 'Akun dihapus' AND city IS NULL AND deleted_at IS NOT NULL`, paidWS.ID); n != 1 {
		t.Fatal("bisnis berbayar tidak dianonimkan")
	}
	if n := countSQL(t, db, `SELECT count(*) FROM users WHERE username = 'korban' OR email = 'korban@contoh.test' OR (id::text = $1 AND (name <> 'Akun dihapus' OR phone IS NOT NULL))`, id); n != 0 {
		t.Fatal("data pribadi akun masih ada")
	}
	if n := countSQL(t, db, `SELECT count(*) FROM sessions WHERE user_id::text = $1`, id); n != 0 {
		t.Fatal("sesi masih ada")
	}
	if files, _ := filepath.Glob(filepath.Join(s.Cfg.UploadDir, "*")); len(files) != 0 {
		for _, f := range files {
			_, err := os.Stat(f)
			t.Errorf("berkas bukti masih ada: %s (%v)", f, err)
		}
	}
	if w := victim.call("GET", "/api/v1/auth/session", "", nil); w.Code != http.StatusUnauthorized {
		t.Fatalf("sesi customer setelah dihapus: %d; want 401", w.Code)
	}
	// Customer lain tidak tersentuh.
	after := workspaceRows(t, s, otherWS.ID)
	for tb, n := range otherBefore {
		if after[tb] != n {
			t.Errorf("data customer lain berubah di %s: %d -> %d", tb, n, after[tb])
		}
	}
	// Pendapatan dan bagi hasil tetap terhitung.
	for _, p := range []string{"/api/admin/v1/overview", "/api/admin/v1/revenue-share", "/api/admin/v1/customers", "/api/admin/v1/payment-proofs?status=all", "/api/admin/v1/audit-logs"} {
		if w := adm.call("GET", p, "", nil); w.Code != http.StatusOK {
			t.Fatalf("GET %s: %d %s", p, w.Code, w.Body)
		}
	}
	if n := countSQL(t, db, `SELECT COALESCE(sum(amount), 0)::int FROM payments`); n != int(billed) {
		t.Fatalf("total pembayaran = %d; want %d", n, int(billed))
	}
	if w := adm.call("POST", "/api/admin/v1/users/"+id+"/delete", "", map[string]any{"confirm": "korban"}); w.Code != http.StatusNotFound {
		t.Fatalf("hapus dua kali: %d; want 404", w.Code)
	}

	// Tanpa blokir: username dan email yang sama bisa daftar lagi.
	again := newCustomer(t, h, "korban")
	if ws := again.createWS("Mulai Lagi"); ws.Status != "trial" {
		t.Fatalf("bisnis akun baru = %q; want trial", ws.Status)
	}
}

func TestAdminDeleteUser_BanAndUnban(t *testing.T) {
	s, h := newIntegrationServer(t)
	db := s.DB
	box := captureMail(s)
	adm := adminClient(t, s)
	newCustomer(t, h, "nakal")
	id := userID(t, s, "nakal")

	// Pendaftaran yang sudah menunggu kode sebelum email diblokir juga harus gagal.
	pending := anon(t, h)
	expectOTP(t, pending.call("POST", "/api/v1/auth/register", "", regBody("antre", "antre@contoh.test")))

	if w := adm.call("POST", "/api/admin/v1/users/"+id+"/delete", "", map[string]any{"confirm": "nakal", "ban": true, "reason": "spam"}); w.Code != http.StatusOK {
		t.Fatalf("hapus + blokir: %d %s", w.Code, w.Body)
	}
	// Akun tanpa pembayaran hilang total.
	if n := countSQL(t, db, `SELECT count(*) FROM users WHERE id::text = $1`, id); n != 0 {
		t.Fatal("baris user masih ada")
	}
	for _, email := range []string{"nakal@contoh.test", "NAKAL@Contoh.Test"} {
		if w := anon(t, h).call("POST", "/api/v1/auth/register", "", regBody("nakal2", email)); w.Code != http.StatusForbidden || errCode(t, w) != "email_banned" {
			t.Fatalf("daftar dengan %s: %d %s; want 403 email_banned", email, w.Code, w.Body)
		}
	}
	execSQL(t, db, `INSERT INTO banned_emails (email) VALUES ('antre@contoh.test')`)
	if w := pending.verify(box.code(t, "antre@contoh.test")); w.Code != http.StatusForbidden {
		t.Fatalf("verifikasi setelah diblokir: %d %s; want 403", w.Code, w.Body)
	}
	if n := countSQL(t, db, `SELECT count(*) FROM users WHERE username = 'antre'`); n != 0 {
		t.Fatal("akun dibuat untuk email yang diblokir")
	}

	var banID string
	if err := db.QueryRow(context.Background(), `SELECT id::text FROM banned_emails WHERE email = 'nakal@contoh.test' AND reason = 'spam'`).Scan(&banID); err != nil {
		t.Fatal(err)
	}
	if w := adm.call("GET", "/api/admin/v1/banned-emails", "", nil); w.Code != http.StatusOK || countData(t, w) != 2 {
		t.Fatalf("daftar blokir: %d %s", w.Code, w.Body)
	}
	// Admin biasa boleh melihat, tidak boleh menghapus atau membuka blokir.
	execSQL(t, db, `UPDATE admins SET role = 'admin'`)
	if w := adm.call("DELETE", "/api/admin/v1/banned-emails/"+banID, "", nil); w.Code != http.StatusForbidden {
		t.Fatalf("admin biasa buka blokir: %d; want 403", w.Code)
	}
	if w := adm.call("POST", "/api/admin/v1/users/"+id+"/delete", "", map[string]any{"confirm": "nakal"}); w.Code != http.StatusForbidden {
		t.Fatalf("admin biasa hapus akun: %d; want 403", w.Code)
	}
	execSQL(t, db, `UPDATE admins SET role = 'superadmin'`)
	if w := adm.call("DELETE", "/api/admin/v1/banned-emails/"+banID, "", nil); w.Code != http.StatusOK {
		t.Fatalf("buka blokir: %d %s", w.Code, w.Body)
	}
	newCustomer(t, h, "nakal")
}

func TestAdminDeleteUser_WhatsAppServiceDown(t *testing.T) {
	s, h := newIntegrationServer(t)
	db := s.DB
	captureMail(s)
	adm := adminClient(t, s)
	ws := newCustomer(t, h, "pakai_qr").createWS("Toko QR")
	execSQL(t, db, `INSERT INTO wa_sessions (workspace_id, status, device_jid) VALUES ($1::uuid, 'connected', '628111:1@s.whatsapp.net')`, ws.ID)
	id := userID(t, s, "pakai_qr")

	s.Cfg.QRServiceURL = "http://127.0.0.1:1" // tidak ada yang mendengarkan
	if w := adm.call("POST", "/api/admin/v1/users/"+id+"/delete", "", map[string]any{"confirm": "pakai_qr"}); w.Code != http.StatusBadGateway {
		t.Fatalf("hapus saat waqr mati: %d %s; want 502", w.Code, w.Body)
	}
	if n := countSQL(t, db, `SELECT count(*) FROM users WHERE id::text = $1 AND deleted_at IS NULL`, id); n != 1 {
		t.Fatal("akun tidak boleh terhapus saat WhatsApp gagal diputus")
	}

	var called []string
	srv := newFakeQR(t, &called)
	s.Cfg.QRServiceURL = srv
	if w := adm.call("POST", "/api/admin/v1/users/"+id+"/delete", "", map[string]any{"confirm": "pakai_qr"}); w.Code != http.StatusOK {
		t.Fatalf("hapus: %d %s", w.Code, w.Body)
	}
	if len(called) != 1 || called[0] != "DELETE /sessions/"+ws.ID+" "+testServiceToken {
		t.Fatalf("panggilan ke waqr = %v", called)
	}
}
