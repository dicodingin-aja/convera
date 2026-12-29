package core

import (
	"context"
	"time"
)

// EventMaxAge: Meta menolak event yang event_time-nya lebih tua dari ini.
const EventMaxAge = 7 * 24 * time.Hour

// EventDeadlineSQL: batas waktu kirim sebuah event (baris `events` ber-alias `e`, `leads` ber-alias `l`).
// 7 hari sejak kejadian; mode WABA juga dibatasi jendela atribusi klik iklan (LEAST mengabaikan NULL).
const EventDeadlineSQL = `LEAST(e.event_time + interval '7 days', CASE WHEN e.mode = 'waba' THEN l.attribution_expires_at END)`

// ExpireEvents menandai event yang belum terkirim (queued, pending_value) dan sudah lewat batas waktu menjadi
// 'skipped', sehingga tidak pernah diambil untuk dikirim. Idempoten.
func ExpireEvents(ctx context.Context, db DBTX) (int64, error) {
	tag, err := db.Exec(ctx, `
UPDATE events SET status = 'skipped', error_code = 'event_expired',
       error_message = 'Sudah lewat batas 7 hari, tidak dikirim ke Meta.', next_retry_at = NULL
WHERE id IN (
  SELECT e.id FROM events e LEFT JOIN leads l ON l.id = e.lead_id
  WHERE e.status IN ('queued', 'pending_value') AND `+EventDeadlineSQL+` <= now()
  FOR UPDATE OF e SKIP LOCKED)`)
	return tag.RowsAffected(), err
}
