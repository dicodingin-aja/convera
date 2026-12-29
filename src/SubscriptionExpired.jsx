import React, { useEffect, useState } from 'react';
import { appConfig } from './services/config.js';

// Pemberitahuan langganan habis: popup sekali per workspace per sesi tab, plus kartu tetap di Overview.
const TEXT = {
  trial: ['Masa trial sudah habis', 'Pilih paket supaya fitur terbuka lagi dan event kembali dikirim ke Meta.'],
  stopped: ['Langganan dihentikan', 'Langganan workspace ini dihentikan. Hubungi support untuk mengaktifkannya lagi.'],
  inactive: ['Langganan belum aktif', 'Bayar paket untuk mulai memakai fitur di workspace ini.'],
  pending: ['Pembayaran menunggu verifikasi', 'Periode sebelumnya sudah habis. Fitur terbuka lagi setelah bukti transfer diverifikasi.'],
  expired: ['Langganan sudah habis', 'Perpanjang supaya fitur terbuka lagi dan event kembali dikirim ke Meta.'],
};

export const expiredKind = (sub) => {
  if (sub.status === 'stopped') return 'stopped';
  if (sub.status === 'pending') return 'pending';
  if (sub.current_period_end) return 'expired';
  return sub.trial_until ? 'trial' : 'inactive';
};

const waLink = (workspace, title) => {
  const d = appConfig.csPhone.replace(/\D/g, '');
  const text = `Halo Convera Support, saya butuh bantuan untuk workspace "${workspace}": ${title.toLowerCase()}.`;
  return 'https://wa.me/' + (d.startsWith('0') ? '62' + d.slice(1) : d) + '?text=' + encodeURIComponent(text);
};

const btn = { display: 'inline-flex', alignItems: 'center', justifyContent: 'center', height: 44, padding: '0 18px', border: 'none', borderRadius: 10, fontFamily: 'inherit', fontSize: 14, fontWeight: 600, cursor: 'pointer', textDecoration: 'none' };

function Actions({ workspace, title, onRenew }) {
  return (
    <div style={{ display: 'flex', gap: 10, flexWrap: 'wrap' }}>
      <button type="button" onClick={onRenew} style={{ ...btn, flex: '1 1 160px', background: 'var(--accent)', color: '#fff' }}>Pilih paket</button>
      <a href={waLink(workspace, title)} target="_blank" rel="noreferrer" style={{ ...btn, flex: '1 1 160px', background: 'var(--surface)', color: 'var(--text)', boxShadow: 'inset 0 0 0 1px var(--border)' }}>WhatsApp Support</a>
    </div>
  );
}

export function SubscriptionNotice({ kind, workspace, onRenew }) {
  const [title, body] = TEXT[kind];
  return (
    <div role="alert" style={{ display: 'flex', flexDirection: 'column', gap: 12, padding: 20, marginBottom: 16, borderRadius: 14, background: 'var(--accentSoft)', color: 'var(--text)' }}>
      <b style={{ fontSize: 17, color: 'var(--accentText)' }}>{title}</b>
      <span style={{ fontSize: 14, lineHeight: 1.55 }}>{body} Support: {appConfig.csPhone}</span>
      <div style={{ maxWidth: 420 }}><Actions workspace={workspace} title={title} onRenew={onRenew} /></div>
    </div>
  );
}

export function SubscriptionPopup({ themeStyle, kind, workspace, slug, onRenew }) {
  const key = 'convera:subNotice:' + slug + ':' + kind;
  const seen = () => { try { return sessionStorage.getItem(key) === '1'; } catch { return false; } };
  const [open, setOpen] = useState(() => !seen());
  const close = () => { try { sessionStorage.setItem(key, '1'); } catch { /* abaikan */ } setOpen(false); };
  useEffect(() => {
    if (!open) return undefined;
    const onKey = (e) => { if (e.key === 'Escape') close(); };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [open]);
  if (!open) return null;
  const [title, body] = TEXT[kind];
  return (
    <div style={{ ...themeStyle, position: 'fixed', inset: 0, zIndex: 250, display: 'flex', alignItems: 'center', justifyContent: 'center', padding: 16, background: 'rgba(0,0,0,.5)' }} onClick={close}>
      <section role="dialog" aria-modal="true" aria-labelledby="sub-expired-title" onClick={(e) => e.stopPropagation()} style={{ width: '100%', maxWidth: 420, display: 'flex', flexDirection: 'column', gap: 14, padding: 24, borderRadius: 18, background: 'var(--bg)', color: 'var(--text)' }}>
        <h2 id="sub-expired-title" style={{ margin: 0, fontSize: 21, fontWeight: 600 }}>{title}</h2>
        <p style={{ margin: 0, fontSize: 14, lineHeight: 1.55, color: 'var(--muted)' }}><b style={{ color: 'var(--text)' }}>{workspace}</b> · {body} Data kamu tetap tersimpan.</p>
        <Actions workspace={workspace} title={title} onRenew={() => { close(); onRenew(); }} />
        <span style={{ fontSize: 13, color: 'var(--muted)', textAlign: 'center' }}>Support: {appConfig.csPhone}</span>
        <button type="button" onClick={close} style={{ ...btn, height: 36, background: 'transparent', color: 'var(--muted)' }}>Nanti saja</button>
      </section>
    </div>
  );
}
