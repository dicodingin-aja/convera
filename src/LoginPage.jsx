import React, { useState } from 'react';
import { login, register } from './services/auth.js';
import { appConfig } from './services/config.js';
import OtpPage from './OtpPage.jsx';

const field = { width: '100%', height: 44, padding: '0 12px', border: '1px solid var(--border)', borderRadius: 10, background: 'var(--input)', color: 'var(--text)', fontFamily: 'inherit', fontSize: 14, outline: 'none', boxSizing: 'border-box' };

export default function LoginPage({ themeStyle, onLogin }) {
  const read = (k) => { try { return sessionStorage.getItem(k) || ''; } catch { return ''; } };
  const [info] = useState(() => read('convera:notice'));
  // 'login' | 'register' | 'otp'
  const [mode, setMode] = useState('login');
  const [name, setName] = useState('');
  const [username, setUsername] = useState('');
  const [email, setEmail] = useState('');
  const [phone, setPhone] = useState('');
  const [password, setPassword] = useState('');
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  const [showPw, setShowPw] = useState(false);
  // Sesi pending menunggu OTP: { session, email }
  const [pendingSession, setPendingSession] = useState(null);

  const submit = async (event) => {
    event.preventDefault();
    setBusy(true);
    setError('');
    try {
      if (mode === 'register') {
        const { session, otpRequired } = await register({ name, username, email, phone, password });
        if (otpRequired) {
          setPendingSession({ session, email });
          setMode('otp');
        } else {
          onLogin(session);
        }
      } else {
        onLogin(await login(username, password));
      }
    } catch (e) {
      setError(e.message || 'Gagal');
      setBusy(false);
    }
  };

  if (mode === 'otp') {
    return (
      <OtpPage
        themeStyle={themeStyle}
        email={pendingSession?.email || email}
        onVerified={() => onLogin({ ...pendingSession?.session, pending: false })}
        onBack={() => { setMode('register'); setError(''); setBusy(false); }}
      />
    );
  }

  return (
    <div style={{ ...themeStyle, minHeight: '100vh', display: 'flex', alignItems: 'center', justifyContent: 'center', padding: 20, background: 'var(--bg)', color: 'var(--text)' }}>
      <form onSubmit={submit} style={{ width: 'min(400px, 100%)', background: 'var(--surface)', borderRadius: 16, padding: 32, display: 'flex', flexDirection: 'column', gap: 18, boxShadow: '0 20px 50px -25px rgba(0,0,0,.35)' }}>
        <div style={{ display: 'flex', alignItems: 'center', gap: 10 }}>
          <img src="/convera-simbol.png" width="30" height="30" alt="Convera" style={{ display: "block", flex: "none" }} />
          <span style={{ fontSize: 22, fontWeight: 800, letterSpacing: '-0.035em' }}>Convera</span>
        </div>
        <div>
          <h1 style={{ margin: 0, fontSize: 20 }}>{mode === 'register' ? 'Buat akun baru' : 'Masuk ke akun kamu'}</h1>
          <p style={{ margin: '6px 0 0', color: 'var(--muted)', fontSize: 13 }}>Lacak penjualan dari iklan WhatsApp kamu.</p>
        </div>
        {mode === 'register' ? (
          <label style={{ display: 'flex', flexDirection: 'column', gap: 7, fontSize: 13, fontWeight: 700 }}>
            Nama lengkap
            <input autoComplete="name" autoFocus value={name} onChange={(e) => setName(e.target.value)} placeholder="Nama kamu" style={field} />
          </label>
        ) : null}
        <label style={{ display: 'flex', flexDirection: 'column', gap: 7, fontSize: 13, fontWeight: 700 }}>
          Username
          <input autoComplete="username" autoCapitalize="none" spellCheck={false} autoFocus={mode === 'login'} value={username} onChange={(e) => setUsername(e.target.value)} placeholder="namabisnis" style={field} />
        </label>
        {mode === 'register' ? (
          <>
            <label style={{ display: 'flex', flexDirection: 'column', gap: 7, fontSize: 13, fontWeight: 700 }}>
              Email
              <input type="email" autoComplete="email" value={email} onChange={(e) => setEmail(e.target.value)} placeholder="nama@bisnis.id" style={field} />
            </label>
            <label style={{ display: 'flex', flexDirection: 'column', gap: 7, fontSize: 13, fontWeight: 700 }}>
              Nomor telepon / WhatsApp
              <input type="tel" autoComplete="tel" value={phone} onChange={(e) => setPhone(e.target.value)} placeholder="0812-3456-7890" style={field} />
            </label>
          </>
        ) : null}
        <label style={{ display: 'flex', flexDirection: 'column', gap: 7, fontSize: 13, fontWeight: 700 }}>
          Password
          <div style={{ position: 'relative' }}>
            <input type={showPw ? 'text' : 'password'} autoComplete={mode === 'register' ? 'new-password' : 'current-password'} value={password} onChange={(e) => setPassword(e.target.value)} style={{ ...field, paddingRight: 44 }} />
            <button type="button" onClick={() => setShowPw((v) => !v)} aria-label={showPw ? 'Sembunyikan password' : 'Tampilkan password'} aria-pressed={showPw} title={showPw ? 'Sembunyikan password' : 'Tampilkan password'}
              style={{ position: 'absolute', top: 0, right: 0, width: 44, height: 44, display: 'flex', alignItems: 'center', justifyContent: 'center', border: 0, background: 'none', color: 'var(--muted)', cursor: 'pointer' }}>
              <svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
                <path d="M2 12s3.6-7 10-7 10 7 10 7-3.6 7-10 7S2 12 2 12z" />
                <circle cx="12" cy="12" r="3" />
                {showPw ? <path d="M3 3l18 18" /> : null}
              </svg>
            </button>
          </div>
        </label>
        {info ? <div role="status" style={{ color: 'var(--accent)', fontSize: 13, fontWeight: 600 }}>{info}</div> : null}
        {error ? <div role="alert" style={{ color: 'var(--danger)', fontSize: 13, fontWeight: 600 }}>{error}</div> : null}
        <button type="submit" disabled={busy} style={{ height: 44, border: 0, borderRadius: 10, background: 'var(--accent)', color: '#fff', fontFamily: 'inherit', fontSize: 14, fontWeight: 700, cursor: busy ? 'default' : 'pointer', opacity: busy ? 0.7 : 1 }}>{busy ? 'Memproses…' : mode === 'register' ? 'Daftar' : 'Masuk'}</button>
        {appConfig.backendEnabled ? (
          <div style={{ display: 'flex', flexDirection: 'column', gap: 6, alignItems: 'center' }}>
            <button type="button" onClick={() => { setMode(mode === 'login' ? 'register' : 'login'); setError(''); }} style={{ border: 0, background: 'none', color: 'var(--accent)', fontFamily: 'inherit', fontSize: 13, fontWeight: 600, cursor: 'pointer' }}>{mode === 'login' ? 'Belum punya akun? Daftar' : 'Kembali ke halaman masuk'}</button>
            {mode === 'login' ? <span style={{ color: 'var(--muted)', fontSize: 12 }}>Lupa password? Hubungi tim Convera.</span> : null}
          </div>
        ) : null}
        {!appConfig.backendEnabled ? <p style={{ margin: 0, color: 'var(--muted)', fontSize: 12, textAlign: 'center' }}>Mode demo: username apa saja + password minimal 6 karakter. Belum terhubung ke server.</p> : null}
      </form>
    </div>
  );
}
