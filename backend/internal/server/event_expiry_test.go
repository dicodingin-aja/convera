package server

// Uji batas 7 hari: event yang lewat tidak ikut dikirim, tidak bisa diisi nilainya, dan tidak bisa dikirim ulang.

import (
	"context"
	"net/http"
	"testing"
)

func TestEventExpiry_SevenDays(t *testing.T) {
	f := newSlotFixture(t)
	if got := f.chat(t, ""); got != "sent" {
		t.Fatalf("event awal = %s; want sent", got)
	}
	var id string
	if err := f.db.QueryRow(context.Background(), `SELECT id::text FROM events WHERE workspace_id = $1::uuid`, f.ws.ID).Scan(&id); err != nil {
		t.Fatal(err)
	}
	set := func(status string, age string) {
		execSQL(t, f.db, `UPDATE events SET status = $2, event_time = now() - $3::interval, next_retry_at = now(), error_code = NULL WHERE id = $1::uuid`, id, status, age)
	}
	skipped := func() int {
		return countSQL(t, f.db, `SELECT count(*) FROM events WHERE id = $1::uuid AND status = 'skipped' AND error_code = 'event_expired'`, id)
	}

	// Antre tapi sudah lewat 7 hari: tidak dikirim ke Meta.
	set("queued", "8 days")
	before := f.calls.Load()
	if _, err := f.d.RunOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	if f.calls.Load() != before || skipped() != 1 {
		t.Fatalf("event lewat 7 hari: panggilan Meta +%d, skipped = %d", f.calls.Load()-before, skipped())
	}

	// Menunggu nilai dan sudah lewat: nilai tidak bisa diisi lagi.
	set("pending_value", "8 days")
	if w := f.a.call("PUT", "/api/v1/events/"+id+"/value", f.ws.Slug, map[string]any{"value": 5000}); w.Code != http.StatusConflict {
		t.Fatalf("isi nilai event lewat 7 hari = %d %s; want 409", w.Code, w.Body)
	}
	if skipped() != 1 {
		t.Fatal("event pending_value lewat 7 hari harus jadi kedaluwarsa")
	}

	// Gagal dan sudah lewat: tidak bisa dikirim ulang.
	set("failed", "8 days")
	if w := f.a.call("POST", "/api/v1/events/"+id+"/retry", f.ws.Slug, nil); w.Code != http.StatusConflict {
		t.Fatalf("kirim ulang event lewat 7 hari = %d %s; want 409", w.Code, w.Body)
	}

	// Masih dalam batas: nilai bisa diisi dan masuk antrean.
	set("pending_value", "6 days")
	if w := f.a.call("PUT", "/api/v1/events/"+id+"/value", f.ws.Slug, map[string]any{"value": 5000}); w.Code != http.StatusOK {
		t.Fatalf("isi nilai = %d %s", w.Code, w.Body)
	}
}
