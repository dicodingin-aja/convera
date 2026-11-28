package adminapi

// Akun customer: daftar akun terdaftar, hapus permanen (dengan opsi blokir email), dan daftar email yang diblokir.
//
// Hapus akun menghilangkan semua data pribadi dan data bisnis. Yang tersisa hanya catatan uang (tabel payments)
// agar pendapatan dan bagi hasil tidak berubah; akun dan bisnis pemilik pembayaran itu dianonimkan menjadi
// "Akun dihapus". Username dan email bisa dipakai mendaftar lagi, kecuali emailnya diblokir.

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/dicodingin-aja/convera/backend/internal/httpx"
	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"
)

const deletedName = "Akun dihapus"

func (s *Server) listUsers(c *gin.Context) {
	w := &httpx.Where{}
	w.Raw("u.deleted_at IS NULL")
	if q := strings.TrimSpace(c.Query("q")); q != "" {
		w.Add(`(u.name ILIKE '%' || ? || '%' OR u.username::text ILIKE '%' || ? || '%' OR u.email::text ILIKE '%' || ? || '%' OR u.phone ILIKE '%' || ? || '%')`, httpx.EscapeLike(q))
	}
	page, per, off := httpx.Paging(c)
	var total int
	if err := s.DB.QueryRow(c, `SELECT count(*) FROM users u WHERE `+w.SQL(), w.Args...).Scan(&total); err != nil {
		httpx.ServerError(c, err)
		return
	}
	rows, err := httpx.Query(c, s.DB, fmt.Sprintf(`
SELECT u.id::text AS id, u.username::text AS username, u.email::text AS email, u.name, u.phone, u.status, u.created_at, u.last_seen_at,
  (SELECT count(*) FROM workspaces x WHERE x.owner_user_id = u.id AND x.deleted_at IS NULL) AS workspaces,
  (SELECT string_agg(x.name, ', ' ORDER BY x.created_at) FROM workspaces x WHERE x.owner_user_id = u.id AND x.deleted_at IS NULL) AS workspace_names,
  (SELECT count(*) FROM payments p JOIN workspaces x ON x.id = p.workspace_id WHERE x.owner_user_id = u.id) AS payments
FROM users u WHERE %s ORDER BY u.created_at DESC, u.id LIMIT %d OFFSET %d`, w.SQL(), per, off), w.Args...)
	if err != nil {
		httpx.ServerError(c, err)
		return
	}
	httpx.Page(c, rows, page, per, total)
}

// disconnectWhatsApp membatalkan tautan perangkat WhatsApp (mode QR) lewat layanan sesi, selagi baris wa_sessions
// masih ada. warning diisi bila layanan sesi tidak dikonfigurasi padahal ada perangkat tertaut.
func (s *Server) disconnectWhatsApp(ctx context.Context, userID string) (warning string, err error) {
	rows, err := s.DB.Query(ctx, `SELECT ws.workspace_id::text FROM wa_sessions ws JOIN workspaces w ON w.id = ws.workspace_id
		WHERE w.owner_user_id::text = $1 AND ws.device_jid IS NOT NULL`, userID)
	if err != nil {
		return "", err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil || len(ids) == 0 {
		return "", err
	}
	if s.Cfg.QRServiceURL == "" {
		return "Layanan WhatsApp tidak dikonfigurasi di API admin, jadi perangkat tertaut perlu dicabut dari ponsel customer.", nil
	}
	client := &http.Client{Timeout: 15 * time.Second}
	for _, id := range ids {
		req, err := http.NewRequestWithContext(ctx, http.MethodDelete, s.Cfg.QRServiceURL+"/sessions/"+id, nil)
		if err != nil {
			return "", err
		}
		req.Header.Set("X-Service-Token", s.Cfg.QRServiceToken)
		resp, err := client.Do(req)
		if err != nil {
			return "", err
		}
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
		resp.Body.Close()
		if resp.StatusCode >= 300 {
			return "", fmt.Errorf("layanan sesi WhatsApp menjawab %d", resp.StatusCode)
		}
	}
	return "", nil
}

type deleteResult struct {
	Workspaces   int      // jumlah bisnis milik akun
	PaymentsKept int      // catatan pembayaran yang dipertahankan tanpa identitas
	Files        []string // berkas bukti transfer yang harus dihapus setelah commit
}

// purgeUser menghapus akun beserta seluruh datanya di dalam transaksi tx. Baris user sudah dikunci pemanggil.
func purgeUser(ctx context.Context, tx pgx.Tx, userID, email, username string) (res deleteResult, err error) {
	collect := func(q string, args ...any) ([]string, error) {
		rows, err := tx.Query(ctx, q, args...)
		if err != nil {
			return nil, err
		}
		return pgx.CollectRows(rows, pgx.RowTo[string])
	}
	// Termasuk workspace yang sebelumnya sudah dihapus customer sendiri.
	wsIDs, err := collect(`SELECT id::text FROM workspaces WHERE owner_user_id::text = $1 FOR UPDATE`, userID)
	if err != nil {
		return res, err
	}
	res.Workspaces = len(wsIDs)
	// Kunci langganan agar aktivasi yang berjalan bersamaan selesai dulu.
	if _, err := tx.Exec(ctx, `SELECT 1 FROM subscriptions WHERE workspace_id::text = ANY($1) FOR UPDATE`, wsIDs); err != nil {
		return res, err
	}
	paidIDs, err := collect(`SELECT DISTINCT workspace_id::text FROM payments WHERE workspace_id::text = ANY($1)`, wsIDs)
	if err != nil {
		return res, err
	}
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM payments WHERE workspace_id::text = ANY($1)`, wsIDs).Scan(&res.PaymentsKept); err != nil {
		return res, err
	}
	proofIDs, err := collect(`SELECT id::text FROM payment_proofs WHERE workspace_id::text = ANY($1)`, wsIDs)
	if err != nil {
		return res, err
	}
	if res.Files, err = collect(`SELECT file_key FROM payment_proofs WHERE workspace_id::text = ANY($1)`, wsIDs); err != nil {
		return res, err
	}

	// Jejak aktivitas: milik customer dihapus; catatan tindakan admin dipertahankan tanpa rinciannya.
	related := append(append([]string{userID}, wsIDs...), proofIDs...)
	if _, err := tx.Exec(ctx, `DELETE FROM audit_logs WHERE (actor_type = 'user' AND actor_id::text = $1)
		OR (actor_type = 'api_key' AND workspace_id::text = ANY($2))`, userID, wsIDs); err != nil {
		return res, err
	}
	if _, err := tx.Exec(ctx, `UPDATE audit_logs SET detail = '{}' WHERE workspace_id::text = ANY($1) OR target_id = ANY($2)`, wsIDs, related); err != nil {
		return res, err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM notifications WHERE user_id::text = $1 OR workspace_id::text = ANY($2)`, userID, wsIDs); err != nil {
		return res, err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM pending_registrations WHERE email = $1 OR username = $2`, email, username); err != nil {
		return res, err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM email_otps WHERE user_id::text = $1`, userID); err != nil {
		return res, err
	}

	// Urutan penting: payments merujuk payment_proofs, dan events/leads merujuk koneksi serta aturan.
	if _, err := tx.Exec(ctx, `UPDATE payments SET payment_proof_id = NULL WHERE workspace_id::text = ANY($1)`, wsIDs); err != nil {
		return res, err
	}
	for _, table := range []string{
		"payment_proofs", "support_access_codes", "events", "lead_messages", "leads", "event_rules", "webhook_inbox",
		"meta_connections", "wa_connections", "wa_sessions", "ad_connections", "ad_insights_daily", "ad_campaign_map",
		"tracked_targets", "api_keys", "daily_stats", "reminder_log", "subscriptions",
	} {
		if _, err := tx.Exec(ctx, `DELETE FROM `+table+` WHERE workspace_id::text = ANY($1)`, wsIDs); err != nil {
			return res, fmt.Errorf("hapus %s: %w", table, err)
		}
	}
	if _, err := tx.Exec(ctx, `DELETE FROM sessions WHERE user_id::text = $1`, userID); err != nil {
		return res, err
	}
	// Bisnis tanpa pembayaran hilang sepenuhnya.
	if _, err := tx.Exec(ctx, `DELETE FROM workspaces WHERE id::text = ANY($1) AND NOT (id::text = ANY($2))`, wsIDs, paidIDs); err != nil {
		return res, err
	}
	if len(paidIDs) == 0 {
		_, err = tx.Exec(ctx, `DELETE FROM users WHERE id::text = $1`, userID)
		return res, err
	}
	// Bisnis yang pernah membayar tinggal cangkang anonim, hanya sebagai pemilik catatan pembayaran.
	if _, err := tx.Exec(ctx, `UPDATE workspaces SET name = $2, category = NULL, city = NULL,
		slug = 'deleted-' || replace(id::text, '-', ''), webhook_slug = replace(gen_random_uuid()::text, '-', ''),
		deleted_at = COALESCE(deleted_at, now()) WHERE id::text = ANY($1)`, paidIDs, deletedName); err != nil {
		return res, err
	}
	_, err = tx.Exec(ctx, `UPDATE users SET deleted_at = now(), status = 'suspended', name = $2, phone = NULL, password_hash = '!',
		last_seen_at = NULL, username = 'deleted-' || substr(replace(id::text, '-', ''), 1, 12),
		email = 'deleted-' || id::text || '@deleted.invalid' WHERE id::text = $1`, userID, deletedName)
	return res, err
}

// deleteUser: POST /users/:id/delete {confirm: <username>, ban, reason}. Hanya superadmin. Tidak bisa dibatalkan.
func (s *Server) deleteUser(c *gin.Context) {
	var in struct {
		Confirm string `json:"confirm"`
		Ban     bool   `json:"ban"`
		Reason  string `json:"reason"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		httpx.Fail(c, http.StatusBadRequest, "bad_request", "Body tidak valid.")
		return
	}
	in.Reason = strings.TrimSpace(in.Reason)
	if len(in.Reason) > 300 {
		bad(c, "Alasan blokir maksimal 300 karakter.")
		return
	}
	userID := c.Param("id")
	notFound := func() { httpx.Fail(c, http.StatusNotFound, "user_not_found", "Akun tidak ditemukan.") }

	// Diperiksa sebelum memutus WhatsApp, agar konfirmasi yang salah tidak mengubah apa pun.
	var username string
	err := s.DB.QueryRow(c, `SELECT username::text FROM users WHERE id::text = $1 AND deleted_at IS NULL`, userID).Scan(&username)
	if errors.Is(err, pgx.ErrNoRows) {
		notFound()
		return
	} else if err != nil {
		httpx.ServerError(c, err)
		return
	}
	if !strings.EqualFold(strings.TrimSpace(in.Confirm), username) {
		bad(c, "Ketik username akun persis untuk konfirmasi hapus.")
		return
	}
	warning, err := s.disconnectWhatsApp(c.Request.Context(), userID)
	if err != nil {
		_ = c.Error(err)
		httpx.Fail(c, http.StatusBadGateway, "wa_unavailable", "Sesi WhatsApp customer gagal diputus, jadi akun belum dihapus. Pastikan layanan WhatsApp (waqr) berjalan lalu coba lagi.")
		return
	}

	tx, err := s.DB.Begin(c)
	if err != nil {
		httpx.ServerError(c, err)
		return
	}
	defer tx.Rollback(c)
	var email string
	err = tx.QueryRow(c, `SELECT email::text, username::text FROM users WHERE id::text = $1 AND deleted_at IS NULL FOR UPDATE`, userID).Scan(&email, &username)
	if errors.Is(err, pgx.ErrNoRows) {
		notFound()
		return
	} else if err != nil {
		httpx.ServerError(c, err)
		return
	}
	res, err := purgeUser(c, tx, userID, email, username)
	if err != nil {
		httpx.ServerError(c, err)
		return
	}
	if in.Ban {
		if _, err := tx.Exec(c, `INSERT INTO banned_emails (email, reason, banned_by) VALUES (lower($1), NULLIF($2,''), $3::uuid)
			ON CONFLICT (email) DO UPDATE SET reason = EXCLUDED.reason, banned_by = EXCLUDED.banned_by, created_at = now()`,
			email, in.Reason, adminID(c)); err != nil {
			httpx.ServerError(c, err)
			return
		}
	}
	// Catatan audit sengaja tanpa nama, username, atau email.
	if err := s.audit(c, tx, "user.delete", "", "user", userID,
		map[string]any{"banned": in.Ban, "workspaces": res.Workspaces, "payments_kept": res.PaymentsKept}); err != nil {
		httpx.ServerError(c, err)
		return
	}
	if err := tx.Commit(c); err != nil {
		httpx.ServerError(c, err)
		return
	}

	filesFailed := 0
	for _, key := range res.Files {
		if err := s.Files.Delete(key); err != nil {
			filesFailed++
			log.Printf("hapus akun %s: berkas bukti %s gagal dihapus: %v", userID, key, err)
		}
	}
	if filesFailed > 0 {
		warning = strings.TrimSpace(fmt.Sprintf("%s %d berkas bukti transfer gagal dihapus dari server; lihat log API admin.", warning, filesFailed))
	}
	httpx.OK(c, gin.H{"deleted": true, "banned": in.Ban, "workspaces": res.Workspaces, "payments_kept": res.PaymentsKept, "warning": warning})
}

// ---------- Email diblokir ----------

func (s *Server) listBannedEmails(c *gin.Context) {
	page, per, off := httpx.Paging(c)
	var total int
	if err := s.DB.QueryRow(c, `SELECT count(*) FROM banned_emails`).Scan(&total); err != nil {
		httpx.ServerError(c, err)
		return
	}
	rows, err := httpx.Query(c, s.DB, fmt.Sprintf(`SELECT b.id::text AS id, b.email::text AS email, b.reason, b.created_at, a.name AS banned_by
		FROM banned_emails b LEFT JOIN admins a ON a.id = b.banned_by ORDER BY b.created_at DESC, b.id LIMIT %d OFFSET %d`, per, off))
	if err != nil {
		httpx.ServerError(c, err)
		return
	}
	httpx.Page(c, rows, page, per, total)
}

// unbanEmail: DELETE /banned-emails/:id. Hanya superadmin.
func (s *Server) unbanEmail(c *gin.Context) {
	tx, err := s.DB.Begin(c)
	if err != nil {
		httpx.ServerError(c, err)
		return
	}
	defer tx.Rollback(c)
	var email string
	err = tx.QueryRow(c, `DELETE FROM banned_emails WHERE id::text = $1 RETURNING email::text`, c.Param("id")).Scan(&email)
	if errors.Is(err, pgx.ErrNoRows) {
		httpx.Fail(c, http.StatusNotFound, "ban_not_found", "Email tidak ada di daftar blokir.")
		return
	} else if err != nil {
		httpx.ServerError(c, err)
		return
	}
	if err := s.audit(c, tx, "email.unban", "", "banned_email", c.Param("id"), map[string]any{"email": email}); err != nil {
		httpx.ServerError(c, err)
		return
	}
	if err := tx.Commit(c); err != nil {
		httpx.ServerError(c, err)
		return
	}
	httpx.OK(c, gin.H{"unbanned": true})
}
