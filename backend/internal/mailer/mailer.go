// Package mailer mengirim email transaksional via SMTP.
// Bila SMTP_HOST tidak diisi, semua pengiriman diabaikan tanpa error (berguna di dev/test).
package mailer

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"fmt"
	"math/big"
	"net"
	"net/smtp"
	"strings"
	"time"

	"github.com/dicodingin-aja/convera/backend/internal/config"
)

const smtpTimeout = 15 * time.Second

// Mailer memegang konfigurasi koneksi SMTP.
type Mailer struct {
	host     string
	port     string
	username string
	password string
	from     string
	secure   bool // true = port 465 implicit TLS, false = STARTTLS (587)
}

// NewFromConfig membuat Mailer dari konfigurasi aplikasi.
// Mengembalikan nil bila SMTP_HOST kosong.
func NewFromConfig(cfg *config.Config) *Mailer {
	if cfg.SMTPHost == "" {
		return nil
	}
	from := cfg.SMTPFrom
	if from == "" {
		from = cfg.SMTPUsername
	}
	return &Mailer{
		host:     cfg.SMTPHost,
		port:     cfg.SMTPPort,
		username: cfg.SMTPUsername,
		password: cfg.SMTPPass,
		from:     from,
		secure:   cfg.SMTPSecure,
	}
}

// GenerateOTP membuat kode OTP 6 digit acak beserta hash SHA-256-nya.
func GenerateOTP() (code string, hash []byte, err error) {
	n, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
	if err != nil {
		return "", nil, err
	}
	code = fmt.Sprintf("%06d", n.Int64())
	sum := sha256.Sum256([]byte(code))
	return code, sum[:], nil
}

// VerifyOTP memeriksa apakah code cocok dengan storedHash (constant-time comparison).
func VerifyOTP(code string, storedHash []byte) bool {
	sum := sha256.Sum256([]byte(code))
	if len(sum) != len(storedHash) {
		return false
	}
	var diff byte
	for i := range sum {
		diff |= sum[i] ^ storedHash[i]
	}
	return diff == 0
}

// SendOTP mengirim OTP lewat goroutine dengan timeout smtpTimeout.
// Bila Mailer nil, langsung return nil.
// Bila SMTP timeout/error, mengembalikan error agar caller bisa log.
func (m *Mailer) SendOTP(toEmail, toName, code string) error {
	if m == nil {
		return nil
	}
	subject := "Kode verifikasi kamu"
	body := fmt.Sprintf(
		"Halo %s,\r\n\r\nKode verifikasi kamu: %s\r\n\r\nKode berlaku 10 menit. Jangan bagikan kode ini ke siapa pun.\r\n\r\nTim Convera",
		toName, code,
	)
	msg := buildMessage(m.from, toEmail, subject, body)

	ctx, cancel := context.WithTimeout(context.Background(), smtpTimeout)
	defer cancel()

	ch := make(chan error, 1)
	go func() {
		ch <- m.send(toEmail, msg)
	}()

	select {
	case err := <-ch:
		return err
	case <-ctx.Done():
		return fmt.Errorf("smtp timeout setelah %v", smtpTimeout)
	}
}

// send melakukan koneksi dan pengiriman SMTP yang sebenarnya.
func (m *Mailer) send(toEmail string, msg []byte) error {
	addr := m.host + ":" + m.port
	auth := newPlainAuth(m.username, m.password)

	if m.secure {
		return m.sendTLS(addr, auth, toEmail, msg)
	}
	return m.sendSTARTTLS(addr, auth, toEmail, msg)
}

// sendSTARTTLS: port 587, upgrade ke TLS dengan STARTTLS.
func (m *Mailer) sendSTARTTLS(addr string, auth smtp.Auth, to string, msg []byte) error {
	conn, err := net.DialTimeout("tcp", addr, smtpTimeout)
	if err != nil {
		return fmt.Errorf("dial smtp: %w", err)
	}
	conn.SetDeadline(time.Now().Add(smtpTimeout)) //nolint:errcheck

	c, err := smtp.NewClient(conn, m.host)
	if err != nil {
		return fmt.Errorf("smtp client: %w", err)
	}
	defer c.Quit() //nolint:errcheck

	tlsCfg := &tls.Config{ServerName: m.host} //nolint:gosec
	if err := c.StartTLS(tlsCfg); err != nil {
		return fmt.Errorf("starttls: %w", err)
	}
	if err := c.Auth(auth); err != nil {
		return fmt.Errorf("smtp auth: %w", err)
	}
	if err := c.Mail(m.from); err != nil {
		return fmt.Errorf("smtp mail from: %w", err)
	}
	if err := c.Rcpt(to); err != nil {
		return fmt.Errorf("smtp rcpt: %w", err)
	}
	w, err := c.Data()
	if err != nil {
		return fmt.Errorf("smtp data: %w", err)
	}
	if _, err := w.Write(msg); err != nil {
		return fmt.Errorf("smtp write: %w", err)
	}
	return w.Close()
}

// sendTLS: port 465, implicit TLS.
func (m *Mailer) sendTLS(addr string, auth smtp.Auth, to string, msg []byte) error {
	tlsCfg := &tls.Config{ServerName: m.host} //nolint:gosec
	conn, err := tls.DialWithDialer(&net.Dialer{Timeout: smtpTimeout}, "tcp", addr, tlsCfg)
	if err != nil {
		return fmt.Errorf("tls dial: %w", err)
	}
	conn.SetDeadline(time.Now().Add(smtpTimeout)) //nolint:errcheck

	c, err := smtp.NewClient(conn, m.host)
	if err != nil {
		return fmt.Errorf("smtp client: %w", err)
	}
	defer c.Quit() //nolint:errcheck

	if err := c.Auth(auth); err != nil {
		return fmt.Errorf("smtp auth: %w", err)
	}
	if err := c.Mail(m.from); err != nil {
		return fmt.Errorf("smtp mail from: %w", err)
	}
	if err := c.Rcpt(to); err != nil {
		return fmt.Errorf("smtp rcpt: %w", err)
	}
	w, err := c.Data()
	if err != nil {
		return fmt.Errorf("smtp data: %w", err)
	}
	if _, err := w.Write(msg); err != nil {
		return fmt.Errorf("smtp write: %w", err)
	}
	return w.Close()
}

// buildMessage membangun pesan MIME sederhana (plain text).
func buildMessage(from, to, subject, body string) []byte {
	var sb strings.Builder
	sb.WriteString("From: Convera <" + from + ">\r\n")
	sb.WriteString("To: " + to + "\r\n")
	sb.WriteString("Subject: " + subject + "\r\n")
	sb.WriteString("MIME-Version: 1.0\r\n")
	sb.WriteString("Content-Type: text/plain; charset=UTF-8\r\n")
	sb.WriteString("\r\n")
	sb.WriteString(body)
	return []byte(sb.String())
}

// plainAuth: implementasi smtp.Auth yang tidak memblokir non-localhost.
// Go's smtp.PlainAuth menolak mengirim kredensial ke host remote sebelum TLS aktif.
// Implementasi ini aman dipakai karena kita selalu upgrade ke TLS (STARTTLS/implicit) sebelum auth.
type plainAuth struct{ username, password string }

func newPlainAuth(username, password string) smtp.Auth {
	return &plainAuth{username, password}
}

func (a *plainAuth) Start(_ *smtp.ServerInfo) (string, []byte, error) {
	return "PLAIN", []byte("\x00" + a.username + "\x00" + a.password), nil
}

func (a *plainAuth) Next(_ []byte, more bool) ([]byte, error) {
	if more {
		return nil, fmt.Errorf("unexpected server challenge")
	}
	return nil, nil
}
