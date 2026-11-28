-- Akun baru dibuat setelah OTP diverifikasi, dan admin bisa memblokir email agar tidak bisa daftar lagi.

-- +goose Up

-- Email yang diblokir admin. Dicek saat pendaftaran (citext: huruf besar/kecil dianggap sama).
CREATE TABLE banned_emails (
  id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  email      citext NOT NULL UNIQUE,
  reason     text CHECK (length(reason) <= 300),
  banned_by  uuid REFERENCES admins (id) ON DELETE SET NULL,
  created_at timestamptz NOT NULL DEFAULT now()
);

-- Pendaftaran yang menunggu kode OTP. Baris di tabel users baru dibuat setelah kodenya benar.
-- Satu baris per percobaan daftar, diikat ke token di cookie pendaftar, sehingga orang lain yang mendaftar
-- memakai email yang sama tidak bisa menimpa data (termasuk password) pendaftaran ini.
CREATE TABLE pending_registrations (
  token_hash    bytea PRIMARY KEY, -- SHA-256 dari token di cookie
  email         citext NOT NULL,
  username      citext NOT NULL,
  name          text NOT NULL,
  phone         text NOT NULL,
  password_hash text NOT NULL,
  code_hash     bytea NOT NULL,
  attempts      integer NOT NULL DEFAULT 0,
  expires_at    timestamptz NOT NULL, -- masa berlaku kode
  created_at    timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX pending_registrations_created_idx ON pending_registrations (created_at);

-- +goose Down
DROP TABLE IF EXISTS pending_registrations;
DROP TABLE IF EXISTS banned_emails;
