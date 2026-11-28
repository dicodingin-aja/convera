import React, { useState, useRef, useEffect } from 'react';
import { verifyOtp, resendOtp } from './services/auth.js';

// Gaya input kotak OTP: 6 kotak terpisah, navigasi otomatis dengan keyboard.
const BOX_STYLE = {
  width: 48,
  height: 56,
  border: '1.5px solid var(--border)',
  borderRadius: 10,
  background: 'var(--input)',
  color: 'var(--text)',
  fontFamily: 'inherit',
  fontSize: 22,
  fontWeight: 700,
  textAlign: 'center',
  outline: 'none',
  boxSizing: 'border-box',
  transition: 'border-color 0.15s, box-shadow 0.15s',
};

const BOX_FOCUSED = {
  borderColor: 'var(--accent)',
  boxShadow: '0 0 0 3px var(--accentSoft)',
};

function OtpInput({ value, onChange, disabled }) {
  const inputs = useRef([]);
  const digits = (value + '      ').slice(0, 6).split('');

  const setDigit = (i, ch) => {
    const arr = digits.slice();
    arr[i] = ch;
    onChange(arr.join('').trimEnd());
  };

  const handleKey = (i, e) => {
    if (e.key === 'Backspace') {
      e.preventDefault();
      if (digits[i].trim()) {
        setDigit(i, ' ');
      } else if (i > 0) {
        setDigit(i - 1, ' ');
        inputs.current[i - 1]?.focus();
      }
      return;
    }
    if (e.key === 'ArrowLeft' && i > 0) { inputs.current[i - 1]?.focus(); return; }
    if (e.key === 'ArrowRight' && i < 5) { inputs.current[i + 1]?.focus(); return; }
  };

  const handleChange = (i, e) => {
    const raw = e.target.value.replace(/\D/g, '');
    if (!raw) return;
    // Paste: isi semua digit sekaligus
    if (raw.length > 1) {
      const filled = (raw + '      ').slice(0, 6);
      onChange(filled.trimEnd());
      inputs.current[Math.min(5, raw.length - 1)]?.focus();
      return;
    }
    setDigit(i, raw[0]);
    if (i < 5) inputs.current[i + 1]?.focus();
  };

  const [focused, setFocused] = useState(-1);

  return (
    <div style={{ display: 'flex', gap: 8, justifyContent: 'center' }}>
      {digits.map((d, i) => (
        <input
          key={i}
          ref={(el) => (inputs.current[i] = el)}
          type="text"
          inputMode="numeric"
          pattern="[0-9]*"
          maxLength={6} // izinkan paste sekaligus
          value={d.trim()}
          disabled={disabled}
          onChange={(e) => handleChange(i, e)}
          onKeyDown={(e) => handleKey(i, e)}
          onFocus={() => setFocused(i)}
          onBlur={() => setFocused(-1)}
          style={{ ...BOX_STYLE, ...(focused === i ? BOX_FOCUSED : {}), opacity: disabled ? 0.6 : 1 }}
          autoFocus={i === 0}
          autoComplete={i === 0 ? 'one-time-code' : 'off'}
        />
      ))}
    </div>
  );
}

const RESEND_COOLDOWN = 60; // detik

export default function OtpPage({ themeStyle, email, onVerified, onBack }) {
  const [code, setCode] = useState('');
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  const [cooldown, setCooldown] = useState(0);
  const [sent, setSent] = useState(false);
  const timerRef = useRef(null);

  // Mulai cooldown setelah pertama kali halaman muncul (OTP sudah dikirim saat register).
  useEffect(() => {
    startCooldown();
    return () => clearInterval(timerRef.current);
  }, []);

  function startCooldown() {
    setCooldown(RESEND_COOLDOWN);
    clearInterval(timerRef.current);
    timerRef.current = setInterval(() => {
      setCooldown((v) => {
        if (v <= 1) { clearInterval(timerRef.current); return 0; }
        return v - 1;
      });
    }, 1000);
  }

  const submit = async (e) => {
    e.preventDefault();
    const trimmed = code.replace(/\s/g, '');
    if (trimmed.length !== 6) { setError('Masukkan 6 digit kode.'); return; }
    setBusy(true);
    setError('');
    try {
      await verifyOtp(trimmed);
      onVerified();
    } catch (err) {
      setError(err.message || 'Verifikasi gagal.');
      setBusy(false);
    }
  };

  const resend = async () => {
    if (cooldown > 0) return;
    setBusy(true);
    setError('');
    try {
      await resendOtp();
      setSent(true);
      startCooldown();
    } catch (err) {
      setError(err.message || 'Gagal mengirim ulang.');
    } finally {
      setBusy(false);
    }
  };

  const maskedEmail = email
    ? email.replace(/^(.{1,3})(.*)(@.*)$/, (_, a, b, c) => a + b.replace(/./g, '·') + c)
    : 'email kamu';

  return (
    <div style={{ ...themeStyle, minHeight: '100vh', display: 'flex', alignItems: 'center', justifyContent: 'center', padding: 20, background: 'var(--bg)', color: 'var(--text)' }}>
      <form onSubmit={submit} style={{ width: 'min(420px, 100%)', background: 'var(--surface)', borderRadius: 16, padding: '36px 32px', display: 'flex', flexDirection: 'column', gap: 20, boxShadow: '0 20px 50px -25px rgba(0,0,0,.35)' }}>

        {/* Header */}
        <div style={{ display: 'flex', alignItems: 'center', gap: 10 }}>
          <img src="/convera-simbol.png" width="30" height="30" alt="Convera" style={{ display: 'block', flex: 'none' }} />
          <span style={{ fontSize: 22, fontWeight: 800, letterSpacing: '-0.035em' }}>Convera</span>
        </div>

        {/* Ikon & judul */}
        <div style={{ display: 'flex', flexDirection: 'column', alignItems: 'center', gap: 10, textAlign: 'center' }}>
          {/* Ikon amplop */}
          <div style={{ width: 56, height: 56, borderRadius: 14, background: 'var(--accentSoft, rgba(184,83,15,0.12))', display: 'flex', alignItems: 'center', justifyContent: 'center' }}>
            <svg width="28" height="28" viewBox="0 0 24 24" fill="none" stroke="var(--accent)" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
              <rect x="2" y="4" width="20" height="16" rx="2"/>
              <path d="m22 7-8.97 5.7a1.94 1.94 0 0 1-2.06 0L2 7"/>
            </svg>
          </div>
          <div>
            <h1 style={{ margin: 0, fontSize: 20, fontWeight: 800 }}>Verifikasi email</h1>
            <p style={{ margin: '6px 0 0', color: 'var(--muted)', fontSize: 13, lineHeight: 1.5 }}>
              Kode 6 digit sudah dikirim ke <strong style={{ color: 'var(--text)' }}>{maskedEmail}</strong>. Berlaku 10 menit.
            </p>
          </div>
        </div>

        {/* Input OTP */}
        <OtpInput value={code} onChange={setCode} disabled={busy} />

        {/* Pesan status/error */}
        {sent && !error ? (
          <div role="status" style={{ color: 'var(--accent)', fontSize: 13, fontWeight: 600, textAlign: 'center' }}>
            Kode baru sudah dikirim!
          </div>
        ) : null}
        {error ? (
          <div role="alert" style={{ color: 'var(--danger)', fontSize: 13, fontWeight: 600, textAlign: 'center', background: 'var(--dangerSoft, rgba(220,38,38,0.08))', borderRadius: 8, padding: '8px 12px' }}>
            {error}
          </div>
        ) : null}

        {/* Tombol verifikasi */}
        <button
          type="submit"
          disabled={busy || code.replace(/\s/g, '').length !== 6}
          style={{ height: 46, border: 0, borderRadius: 10, background: 'var(--accent)', color: '#fff', fontFamily: 'inherit', fontSize: 14, fontWeight: 700, cursor: (busy || code.replace(/\s/g, '').length !== 6) ? 'default' : 'pointer', opacity: (busy || code.replace(/\s/g, '').length !== 6) ? 0.65 : 1, transition: 'opacity 0.15s' }}
        >
          {busy ? 'Memverifikasi…' : 'Verifikasi'}
        </button>

        {/* Kirim ulang & kembali */}
        <div style={{ display: 'flex', flexDirection: 'column', gap: 8, alignItems: 'center' }}>
          <div style={{ fontSize: 13, color: 'var(--muted)', textAlign: 'center' }}>
            Tidak menerima kode?{' '}
            <button
              type="button"
              onClick={resend}
              disabled={cooldown > 0 || busy}
              style={{ border: 0, background: 'none', fontFamily: 'inherit', fontSize: 13, fontWeight: 600, color: cooldown > 0 ? 'var(--muted)' : 'var(--accent)', cursor: cooldown > 0 ? 'default' : 'pointer', padding: 0 }}
            >
              {cooldown > 0 ? `Kirim ulang (${cooldown}s)` : 'Kirim ulang'}
            </button>
          </div>
          {onBack ? (
            <button
              type="button"
              onClick={onBack}
              style={{ border: 0, background: 'none', color: 'var(--muted)', fontFamily: 'inherit', fontSize: 12, cursor: 'pointer', padding: 0 }}
            >
              ← Kembali ke halaman daftar
            </button>
          ) : null}
        </div>
      </form>
    </div>
  );
}
