package server

// Pendaftaran dengan OTP: akun (baris users) baru dibuat setelah kode dari email diverifikasi.
//  1. POST /auth/register    data disimpan di pending_registrations, kode dikirim, cookie pendaftaran dipasang
//  2. POST /auth/otp/verify  kode benar -> akun dibuat dan sesi login dimulai
//  3. POST /auth/otp/resend  kode baru untuk pendaftaran yang sama

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/dicodingin-aja/convera/backend/internal/mailer"
	"github.com/dicodingin-aja/convera/backend/internal/secure"
	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

const (
	otpTTL             = 10 * time.Minute // masa berlaku kode
	registrationTTL    = time.Hour        // masa berlaku pendaftaran (selama ini kode bisa dikirim ulang)
	otpMaxAttempts     = 5                // salah tebak per kode
	registrationCookie = "cv_register"
)

// otpSender dipenuhi *mailer.Mailer; uji memasang pengirim palsu.
type otpSender interface {
	SendOTP(toEmail, toName, code string) error
}

// allowOTPEmail membatasi jumlah email OTP ke satu alamat (5 per 10 menit), dari mana pun permintaannya.
func (s *Server) allowOTPEmail(c *gin.Context, email string) bool {
	if !s.limiter("otpmail|"+strings.ToLower(email), 5.0/600, 5).Allow() {
		fail(c, http.StatusTooManyRequests, "rate_limited", "Terlalu banyak kode dikirim ke email ini. Tunggu beberapa menit.")
		return false
	}
	return true
}

func emailBanned(ctx context.Context, db interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}, email string) (banned bool, err error) {
	err = db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM banned_emails WHERE email = $1)`, email).Scan(&banned)
	return banned, err
}

func failBanned(c *gin.Context) {
	fail(c, http.StatusForbidden, "email_banned", "Email ini tidak bisa dipakai untuk mendaftar. Hubungi Convera.")
}

func (s *Server) setRegistrationCookie(c *gin.Context, value string, maxAge int) {
	c.SetSameSite(http.SameSiteLaxMode)
	c.SetCookie(registrationCookie, value, maxAge, "/", s.Cfg.CookieDomain, s.Cfg.CookieSecure, true)
}

// startRegistration dipanggil register() setelah data lolos validasi.
func (s *Server) startRegistration(c *gin.Context, in credentials, phone, passwordHash string) {
	if banned, err := emailBanned(c, s.DB, in.Email); err != nil {
		serverError(c, err)
		return
	} else if banned {
		failBanned(c)
		return
	}
	// Akun lama berstatus 'pending' (dibuat sebelum aturan ini) tidak menghalangi pemilik email mendaftar ulang.
	var emailUsed, usernameUsed bool
	if err := s.DB.QueryRow(c, `SELECT
		EXISTS (SELECT 1 FROM users WHERE email = $1 AND deleted_at IS NULL AND status <> 'pending'),
		EXISTS (SELECT 1 FROM users WHERE username = $2 AND deleted_at IS NULL AND NOT (status = 'pending' AND email = $1))`,
		in.Email, in.Username).Scan(&emailUsed, &usernameUsed); err != nil {
		serverError(c, err)
		return
	}
	switch {
	case emailUsed:
		fail(c, http.StatusConflict, "email_taken", "Email sudah terdaftar.")
		return
	case usernameUsed:
		fail(c, http.StatusConflict, "username_taken", "Username sudah dipakai.")
		return
	}
	if !s.allowOTPEmail(c, in.Email) {
		return
	}
	token, err1 := secure.RandomToken(32)
	csrf, err2 := secure.RandomToken(16)
	code, codeHash, err3 := mailer.GenerateOTP()
	if err := errors.Join(err1, err2, err3); err != nil {
		serverError(c, err)
		return
	}
	if _, err := s.DB.Exec(c, `DELETE FROM pending_registrations WHERE created_at < now() - make_interval(secs => $1)`, registrationTTL.Seconds()); err != nil {
		serverError(c, err)
		return
	}
	if _, err := s.DB.Exec(c, `INSERT INTO pending_registrations (token_hash, email, username, name, phone, password_hash, code_hash, expires_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7, now() + make_interval(secs => $8))`,
		secure.HashToken(token), in.Email, in.Username, in.Name, phone, passwordHash, codeHash, otpTTL.Seconds()); err != nil {
		serverError(c, err)
		return
	}
	if err := s.Mailer.SendOTP(in.Email, in.Name, code); err != nil {
		_, _ = s.DB.Exec(context.WithoutCancel(c.Request.Context()), `DELETE FROM pending_registrations WHERE token_hash = $1`, secure.HashToken(token))
		_ = c.Error(err)
		fail(c, http.StatusBadGateway, "email_failed", "Kode verifikasi gagal dikirim. Periksa alamat email lalu coba lagi.")
		return
	}
	maxAge := int(registrationTTL.Seconds())
	s.setRegistrationCookie(c, token, maxAge)
	c.SetCookie(csrfCookie, csrf, maxAge, "/", s.Cfg.CookieDomain, s.Cfg.CookieSecure, false)
	okStatus(c, http.StatusAccepted, gin.H{
		"user":         gin.H{"username": in.Username, "email": in.Email, "name": in.Name, "phone": phone},
		"csrf_token":   csrf,
		"otp_required": true,
	})
}

func failRegistrationGone(c *gin.Context) {
	fail(c, http.StatusGone, "registration_expired", "Pendaftaran sudah tidak berlaku. Kembali ke halaman daftar dan isi ulang.")
}

// registrationHash membaca cookie pendaftaran.
func registrationHash(c *gin.Context) ([]byte, bool) {
	t, err := c.Cookie(registrationCookie)
	if err != nil || t == "" {
		failRegistrationGone(c)
		return nil, false
	}
	return secure.HashToken(t), true
}

// verifyOTP: POST /api/v1/auth/otp/verify {code}. Kode benar -> akun dibuat.
func (s *Server) verifyOTP(c *gin.Context) {
	var in struct {
		Code string `json:"code"`
	}
	if err := c.ShouldBindJSON(&in); err != nil || len(in.Code) != 6 {
		fail(c, http.StatusBadRequest, "bad_request", "Kode OTP harus 6 digit.")
		return
	}
	th, found := registrationHash(c)
	if !found {
		return
	}
	// Jatah tebakan dicatat lebih dulu, di luar transaksi pembuatan akun, agar tetap terhitung walau kodenya salah.
	var codeHash []byte
	var attempts int
	var expired bool
	err := s.DB.QueryRow(c, `UPDATE pending_registrations SET attempts = attempts + 1
		WHERE token_hash = $1 AND created_at > now() - make_interval(secs => $2)
		RETURNING code_hash, attempts, expires_at <= now()`, th, registrationTTL.Seconds()).Scan(&codeHash, &attempts, &expired)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		failRegistrationGone(c)
		return
	case err != nil:
		serverError(c, err)
		return
	case attempts > otpMaxAttempts:
		fail(c, http.StatusUnprocessableEntity, "otp_max_attempts", "Terlalu banyak percobaan. Kirim ulang untuk mendapatkan kode baru.")
		return
	case expired:
		fail(c, http.StatusUnprocessableEntity, "otp_expired", "Kode sudah kedaluwarsa. Kirim ulang untuk mendapatkan kode baru.")
		return
	case !mailer.VerifyOTP(in.Code, codeHash):
		fail(c, http.StatusUnprocessableEntity, "otp_invalid", "Kode tidak cocok.")
		return
	}

	tx, err := s.DB.Begin(c)
	if err != nil {
		serverError(c, err)
		return
	}
	defer tx.Rollback(c) //nolint:errcheck
	// Diambil sekaligus dihapus: satu kode hanya bisa membuat satu akun.
	var email, username, name, phone, hash string
	err = tx.QueryRow(c, `DELETE FROM pending_registrations WHERE token_hash = $1 AND code_hash = $2
		RETURNING email::text, username::text, name, phone, password_hash`, th, codeHash).Scan(&email, &username, &name, &phone, &hash)
	if errors.Is(err, pgx.ErrNoRows) {
		failRegistrationGone(c)
		return
	} else if err != nil {
		serverError(c, err)
		return
	}
	// Sisa akun 'pending' versi lama untuk email ini (belum pernah aktif) digantikan: pemilik emailnya sudah terbukti.
	if _, err := tx.Exec(c, `DELETE FROM users u WHERE u.email = $1 AND u.status = 'pending' AND u.deleted_at IS NULL
		AND NOT EXISTS (SELECT 1 FROM workspaces w WHERE w.owner_user_id = u.id)`, email); err != nil {
		serverError(c, err)
		return
	}
	var id string
	err = tx.QueryRow(c, `INSERT INTO users (username, email, password_hash, name, phone) VALUES ($1,$2,$3,$4,$5) RETURNING id::text`,
		username, email, hash, name, phone).Scan(&id)
	if isUnique(err) {
		var pe *pgconn.PgError
		if errors.As(err, &pe) && strings.Contains(pe.ConstraintName, "email") {
			fail(c, http.StatusConflict, "email_taken", "Email sudah terdaftar.")
		} else {
			fail(c, http.StatusConflict, "username_taken", "Username sudah dipakai. Kembali dan pilih username lain.")
		}
		return
	} else if err != nil {
		serverError(c, err)
		return
	}
	// Diperiksa SETELAH insert: bila admin sedang menghapus + memblokir email ini, insert di atas menunggu sampai
	// transaksi admin selesai, sehingga blokirnya terlihat di sini.
	if banned, err := emailBanned(c, tx, email); err != nil {
		serverError(c, err)
		return
	} else if banned {
		failBanned(c)
		return
	}
	if err := tx.Commit(c); err != nil {
		serverError(c, err)
		return
	}
	s.setRegistrationCookie(c, "", -1)
	s.startSession(c, id, http.StatusCreated, username, email, name, phone)
}

// resendOTP: POST /api/v1/auth/otp/resend. Kode baru menggantikan yang lama.
func (s *Server) resendOTP(c *gin.Context) {
	th, found := registrationHash(c)
	if !found {
		return
	}
	var email, name string
	err := s.DB.QueryRow(c, `SELECT email::text, name FROM pending_registrations
		WHERE token_hash = $1 AND created_at > now() - make_interval(secs => $2)`, th, registrationTTL.Seconds()).Scan(&email, &name)
	if errors.Is(err, pgx.ErrNoRows) {
		failRegistrationGone(c)
		return
	} else if err != nil {
		serverError(c, err)
		return
	}
	if banned, err := emailBanned(c, s.DB, email); err != nil {
		serverError(c, err)
		return
	} else if banned {
		failBanned(c)
		return
	}
	if !s.allowOTPEmail(c, email) {
		return
	}
	code, codeHash, err := mailer.GenerateOTP()
	if err != nil {
		serverError(c, err)
		return
	}
	// Kirim dulu: bila gagal, kode lama tetap berlaku.
	if err := s.Mailer.SendOTP(email, name, code); err != nil {
		_ = c.Error(err)
		fail(c, http.StatusBadGateway, "email_failed", "Kode verifikasi gagal dikirim. Coba lagi sebentar.")
		return
	}
	if _, err := s.DB.Exec(c, `UPDATE pending_registrations SET code_hash = $2, attempts = 0, expires_at = now() + make_interval(secs => $3)
		WHERE token_hash = $1`, th, codeHash, otpTTL.Seconds()); err != nil {
		serverError(c, err)
		return
	}
	ok(c, gin.H{"sent": true})
}
