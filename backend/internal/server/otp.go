package server

import (
	"errors"
	"net/http"
	"time"

	"github.com/dicodingin-aja/convera/backend/internal/mailer"
	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"
)

const otpTTL = 10 * time.Minute

// sendOTP membuat kode OTP, menyimpannya ke database, dan mengirimnya ke email user.
// Dipanggil dari register() setelah user berhasil dibuat.
func (s *Server) sendOTP(c *gin.Context, userID, email, name string) error {
	code, hash, err := mailer.GenerateOTP()
	if err != nil {
		return err
	}
	// Upsert: bila user kirim ulang, baris lama ditimpa (index unique pada user_id WHERE used_at IS NULL).
	_, err = s.DB.Exec(c,
		`INSERT INTO email_otps (user_id, code_hash, expires_at)
		 VALUES ($1::uuid, $2, $3)
		 ON CONFLICT (user_id) WHERE used_at IS NULL
		 DO UPDATE SET code_hash = EXCLUDED.code_hash, expires_at = EXCLUDED.expires_at,
		               attempts = 0, created_at = now()`,
		userID, hash, time.Now().Add(otpTTL),
	)
	if err != nil {
		return err
	}
	return s.Mailer.SendOTP(email, name, code)
}

// verifyOTP: POST /api/v1/auth/otp/verify
// Body: { "code": "123456" }
// Cookie sesi harus ada (user sudah "login" tapi statusnya 'pending').
// Setelah OTP valid: status jadi 'active', sesi langsung berlaku penuh.
func (s *Server) verifyOTP(c *gin.Context) {
	userID := c.GetString("user_id")

	if !s.limiter("otp|"+userID, 5.0/300, 5).Allow() { // 5 percobaan / 5 menit
		fail(c, http.StatusTooManyRequests, "rate_limited", "Terlalu banyak percobaan. Tunggu beberapa menit.")
		return
	}

	var in struct {
		Code string `json:"code"`
	}
	if err := c.ShouldBindJSON(&in); err != nil || len(in.Code) != 6 {
		fail(c, http.StatusBadRequest, "bad_request", "Kode OTP harus 6 digit.")
		return
	}

	tx, err := s.DB.Begin(c)
	if err != nil {
		serverError(c, err)
		return
	}
	defer tx.Rollback(c) //nolint:errcheck

	var otpID string
	var codeHash []byte
	var expiresAt time.Time
	var attempts int
	err = tx.QueryRow(c,
		`SELECT id::text, code_hash, expires_at, attempts FROM email_otps
		 WHERE user_id = $1::uuid AND used_at IS NULL
		 ORDER BY created_at DESC LIMIT 1 FOR UPDATE`,
		userID,
	).Scan(&otpID, &codeHash, &expiresAt, &attempts)
	if errors.Is(err, pgx.ErrNoRows) {
		fail(c, http.StatusUnprocessableEntity, "otp_not_found", "Tidak ada kode OTP aktif. Silakan daftar ulang.")
		return
	} else if err != nil {
		serverError(c, err)
		return
	}

	// Tambah hitungan percobaan dulu (mencegah brute-force).
	if _, err := tx.Exec(c, `UPDATE email_otps SET attempts = attempts + 1 WHERE id = $1::uuid`, otpID); err != nil {
		serverError(c, err)
		return
	}

	if attempts >= 5 {
		fail(c, http.StatusUnprocessableEntity, "otp_max_attempts", "Terlalu banyak percobaan. Daftar ulang untuk mendapatkan kode baru.")
		return
	}

	if time.Now().After(expiresAt) {
		if err := tx.Commit(c); err != nil {
			serverError(c, err)
			return
		}
		fail(c, http.StatusUnprocessableEntity, "otp_expired", "Kode sudah kedaluwarsa. Daftar ulang untuk mendapatkan kode baru.")
		return
	}

	if !mailer.VerifyOTP(in.Code, codeHash) {
		if err := tx.Commit(c); err != nil {
			serverError(c, err)
			return
		}
		fail(c, http.StatusUnprocessableEntity, "otp_invalid", "Kode tidak cocok.")
		return
	}

	// Tandai OTP terpakai dan aktifkan akun.
	if _, err := tx.Exec(c, `UPDATE email_otps SET used_at = now() WHERE id = $1::uuid`, otpID); err != nil {
		serverError(c, err)
		return
	}
	if _, err := tx.Exec(c, `UPDATE users SET status = 'active' WHERE id = $1::uuid AND status = 'pending'`, userID); err != nil {
		serverError(c, err)
		return
	}

	if err := tx.Commit(c); err != nil {
		serverError(c, err)
		return
	}

	ok(c, gin.H{"verified": true})
}

// resendOTP: POST /api/v1/auth/otp/resend
// Hanya bisa dipakai bila status akun masih 'pending'.
func (s *Server) resendOTP(c *gin.Context) {
	userID := c.GetString("user_id")

	if !s.limiter("otpresend|"+userID, 1.0/60, 3).Allow() { // 3 kali / 3 menit
		fail(c, http.StatusTooManyRequests, "rate_limited", "Terlalu sering. Tunggu beberapa menit.")
		return
	}

	var email, name, status string
	if err := s.DB.QueryRow(c,
		`SELECT email::text, name, status FROM users WHERE id = $1::uuid AND deleted_at IS NULL`,
		userID,
	).Scan(&email, &name, &status); err != nil {
		serverError(c, err)
		return
	}
	if status != "pending" {
		fail(c, http.StatusBadRequest, "already_verified", "Akun sudah terverifikasi.")
		return
	}
	if err := s.sendOTP(c, userID, email, name); err != nil {
		serverError(c, err)
		return
	}
	ok(c, gin.H{"sent": true})
}
