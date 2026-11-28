import React, { useState } from 'react';
import { ErrorNote, Loading, Modal, useApp } from './ui.jsx';
import { Icon } from './Icon.jsx';
import { api, qs } from './api.js';
import { fmtShort } from './calc.js';
import { useAction, useData, useDebounced } from './hooks.js';

const Pager = ({ total, noun, page, per, onPage }) => {
  const pages = Math.max(1, Math.ceil(total / per));
  if (pages <= 1 && page <= 1) return null;
  return (
    <div className="row between">
      <span className="muted sm">{total} {noun} · halaman {page} dari {pages}</span>
      <span className="row"><button className="btn s" disabled={page <= 1} onClick={() => onPage(page - 1)}>Sebelumnya</button><button className="btn s" disabled={page >= pages} onClick={() => onPage(page + 1)}>Berikutnya</button></span>
    </div>
  );
};

// Hapus permanen akun customer, dengan opsi memblokir emailnya. Konfirmasi dengan mengetik username.
// onDeleted dipanggil begitu terhapus; onFinished saat jendela hasilnya ditutup.
export function DeleteUserModal({ user, onClose, onDeleted, onFinished }) {
  const [confirm, setConfirm] = useState('');
  const [ban, setBan] = useState(false);
  const [reason, setReason] = useState('');
  const [res, setRes] = useState(null);
  const { busy, error, run } = useAction();
  const matches = confirm.trim().toLowerCase() === String(user.username).toLowerCase();
  const submit = async (e) => {
    e.preventDefault();
    if (!matches || busy) return;
    const r = await run(() => api.post(`/users/${user.id}/delete`, { confirm, ban, reason: ban ? reason : '' }));
    if (r) { setRes(r.data); onDeleted?.(); }
  };
  const close = () => { onClose(); if (res) onFinished?.(); };
  return (
    <Modal title={res ? 'Akun dihapus' : `Hapus akun @${user.username}`} onClose={busy ? () => {} : close}>
      {res ? (
        <>
          <div className="card" style={{ gap: 8 }}>
            <b style={{ fontWeight: 600 }}>@{user.username} sudah dihapus</b>
            <span className="muted">{res.workspaces} bisnis beserta datanya dihapus.{res.payments_kept ? ` ${res.payments_kept} catatan pembayaran disimpan tanpa identitas.` : ''}</span>
            <span className="muted">{res.banned ? `${user.email} diblokir dan tidak bisa dipakai daftar lagi.` : `${user.email} masih bisa dipakai daftar lagi.`}</span>
          </div>
          {res.warning ? <div className="warnbox">{res.warning}</div> : null}
          <div className="row" style={{ justifyContent: 'flex-end' }}><button className="btn primary" onClick={close}>Selesai</button></div>
        </>
      ) : (
        <form onSubmit={submit} style={{ display: 'contents' }}>
          <div className="warnbox" style={{ flexDirection: 'column', alignItems: 'flex-start', gap: 6 }}>
            <b style={{ fontWeight: 600 }}>Tidak bisa dibatalkan</b>
            <span>Akun {user.name} ({user.email}), semua bisnisnya, lead, chat, event, koneksi Meta dan WhatsApp, serta bukti transfer dihapus permanen.</span>
            <span>Yang tetap disimpan hanya nominal pembayaran (tertulis "Akun dihapus") agar pendapatan dan Bagi Hasil tidak berubah.</span>
          </div>
          <label className="row nowrap" style={{ gap: 10, cursor: 'pointer', alignItems: 'flex-start' }}>
            <input type="checkbox" checked={ban} onChange={(e) => setBan(e.target.checked)} style={{ width: 18, height: 18, marginTop: 2, accentColor: 'var(--danger)' }} />
            <span><b style={{ fontWeight: 600 }}>Blokir email ini</b><div className="muted sm">{user.email} tidak bisa dipakai daftar lagi sampai blokirnya dibuka.</div></span>
          </label>
          {ban ? (
            <label className="f">Alasan blokir (opsional, hanya terlihat admin)
              <input className="input" maxLength={300} value={reason} onChange={(e) => setReason(e.target.value)} placeholder="mis. Spam atau penyalahgunaan" />
            </label>
          ) : null}
          <label className="f">Ketik username "{user.username}" untuk konfirmasi
            <input className="input" autoComplete="off" autoCapitalize="none" spellCheck={false} value={confirm} onChange={(e) => setConfirm(e.target.value)} />
          </label>
          <ErrorNote>{error}</ErrorNote>
          <div className="row" style={{ justifyContent: 'flex-end' }}>
            <button type="button" className="btn soft" disabled={busy} onClick={close}>Batal</button>
            <button type="submit" className="btn danger" disabled={busy || !matches}>{busy ? 'Menghapus…' : ban ? 'Hapus & blokir email' : 'Hapus akun'}</button>
          </div>
        </form>
      )}
    </Modal>
  );
}

// Semua akun terdaftar, termasuk yang belum membuat bisnis (tidak muncul di daftar Bisnis).
export function AccountsPanel() {
  const { me, refreshPending } = useApp();
  const [q, setQ] = useState('');
  const [page, setPage] = useState(1);
  const [target, setTarget] = useState(null);
  const dq = useDebounced(q);
  const list = useData('/users' + qs({ q: dq.trim(), page, per_page: 20 }));
  const rows = list.data?.data || [];
  const total = list.data?.meta.total || 0;
  const superadmin = me.role === 'superadmin';
  // Setelah akun terakhir di halaman terakhir dihapus, mundur satu halaman.
  const deleted = () => { if (rows.length === 1 && page > 1) setPage(page - 1); else list.reload(); refreshPending(); };
  return (
    <>
      <div className="field" style={{ maxWidth: 420 }}><Icon name="search" size={18} /><input className="input bare" placeholder="Cari nama, username, email, atau telepon…" value={q} onChange={(e) => { setQ(e.target.value); setPage(1); }} /></div>
      {list.error ? <Loading error={list.error} /> : (
        <div className="tablewrap">
          <table>
            <thead><tr><th>Akun</th><th>Kontak</th><th>Bisnis</th><th>Pembayaran</th><th>Daftar</th><th className="right">Aksi</th></tr></thead>
            <tbody>
              {rows.map((u) => (
                <tr key={u.id}>
                  <td><b style={{ fontWeight: 600 }}>{u.name}</b><div className="muted sm">@{u.username}{u.status === 'pending' ? ' · belum verifikasi' : ''}</div></td>
                  <td>{u.email}<div className="muted sm">{u.phone || '—'}</div></td>
                  <td style={{ maxWidth: 240 }}>{u.workspaces || <span className="muted">Belum ada</span>}{u.workspace_names ? <div className="muted sm">{u.workspace_names}</div> : null}</td>
                  <td>{u.payments || '—'}</td>
                  <td>{fmtShort(u.created_at)}</td>
                  <td className="right"><button className="btn s danger" disabled={!superadmin} title={superadmin ? 'Hapus akun beserta semua datanya' : 'Hanya superadmin yang bisa menghapus akun'} onClick={() => setTarget(u)}>Hapus</button></td>
                </tr>
              ))}
              {list.loading && rows.length === 0 ? <tr><td colSpan="6" className="muted">Memuat…</td></tr> : null}
              {!list.loading && rows.length === 0 ? <tr><td colSpan="6" className="muted">Tidak ada akun.</td></tr> : null}
            </tbody>
          </table>
        </div>
      )}
      <Pager total={total} noun="akun" page={page} per={20} onPage={setPage} />
      {target ? <DeleteUserModal user={target} onClose={() => setTarget(null)} onDeleted={deleted} /> : null}
    </>
  );
}

export function BannedPanel() {
  const { me } = useApp();
  const [page, setPage] = useState(1);
  const list = useData('/banned-emails' + qs({ page, per_page: 20 }));
  const { busy, error, run } = useAction();
  const rows = list.data?.data || [];
  const total = list.data?.meta.total || 0;
  const superadmin = me.role === 'superadmin';
  const unban = async (b) => {
    if (!window.confirm(`Buka blokir ${b.email}? Email ini bisa dipakai daftar lagi.`)) return;
    if (await run(() => api.del(`/banned-emails/${b.id}`))) { if (rows.length === 1 && page > 1) setPage(page - 1); else list.reload(); }
  };
  return (
    <>
      <ErrorNote>{error}</ErrorNote>
      {list.error ? <Loading error={list.error} /> : (
        <div className="tablewrap">
          <table>
            <thead><tr><th>Email</th><th>Alasan</th><th>Diblokir oleh</th><th>Tanggal</th><th className="right">Aksi</th></tr></thead>
            <tbody>
              {rows.map((b) => (
                <tr key={b.id}>
                  <td><b style={{ fontWeight: 600 }}>{b.email}</b></td>
                  <td style={{ maxWidth: 280 }}>{b.reason || <span className="muted">—</span>}</td>
                  <td>{b.banned_by || '—'}</td>
                  <td>{fmtShort(b.created_at)}</td>
                  <td className="right"><button className="btn s" disabled={busy || !superadmin} title={superadmin ? undefined : 'Hanya superadmin yang bisa membuka blokir'} onClick={() => unban(b)}>Buka blokir</button></td>
                </tr>
              ))}
              {list.loading && rows.length === 0 ? <tr><td colSpan="5" className="muted">Memuat…</td></tr> : null}
              {!list.loading && rows.length === 0 ? <tr><td colSpan="5" className="muted">Belum ada email yang diblokir.</td></tr> : null}
            </tbody>
          </table>
        </div>
      )}
      <Pager total={total} noun="email" page={page} per={20} onPage={setPage} />
    </>
  );
}
