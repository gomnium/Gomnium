package orm

import (
	"bytes"
	"encoding/json"
	"github.com/DATA-DOG/go-sqlmock"
	"github.com/gomnium/gomnium/mailer"
	"github.com/gomnium/gomnium/mailer/queue"
	"testing"
	"time"
)

func TestStorePayloadConfigurationAndPrewriteBounds(t *testing.T) {
	db, m, e := sqlmock.New()
	must(t, e)
	defer db.Close()
	for _, bound := range []int{0, 1, 4 << 20, queue.MaxPayloadBytes} {
		s, e := New(Options{DB: db, Dialect: "postgres", MaxPayloadBytes: bound})
		must(t, e)
		expected := bound
		if expected == 0 {
			expected = queue.DefaultMaxPayloadBytes
		}
		if s.maxPayloadBytes != expected {
			t.Fatal("wrong storage limit")
		}
	}
	for _, bound := range []int{-1, queue.MaxPayloadBytes + 1} {
		_, e := New(Options{DB: db, Dialect: "postgres", MaxPayloadBytes: bound})
		want(t, e, queue.ErrInvalid)
	}
	s, e := New(Options{DB: db, Dialect: "postgres", MaxPayloadBytes: 2 << 20})
	must(t, e)
	r := queue.Record{Hash: row().PayloadHash, Delivery: payload()}
	r.Delivery.Data = make([]byte, (2<<20)+1)
	_, e = s.Enqueue(t.Context(), r)
	want(t, e, mailer.ErrLimit)
	// No database operation may occur when rejecting oversized/unsafe input.
	r.Delivery = payload()
	r.Delivery.From = "sender\r\n@example.com"
	_, e = s.Enqueue(t.Context(), r)
	want(t, e, queue.ErrInvalid)
	must(t, m.ExpectationsWereMet())
	s, e = New(Options{DB: db, Dialect: "postgres", MaxPayloadBytes: 4 << 20})
	must(t, e)
	r.Delivery = payload()
	r.Delivery.Data = bytes.Repeat([]byte("x"), 3<<20)
	m.ExpectExec(`INSERT INTO.*gomnium_mailer_jobs`).WillReturnResult(sqlmock.NewResult(0, 1))
	_, e = s.Enqueue(t.Context(), r)
	must(t, e)
	must(t, m.ExpectationsWereMet())
}
func TestStoredPayloadCannotBypassClaimLimits(t *testing.T) {
	for _, mode := range []string{"encoded bound", "decoded bound", "envelope", "missing data", "bad recipient", "bad id", "bad JSON", "large valid"} {
		t.Run(mode, func(t *testing.T) {
			s, m := fixture(t)
			s.maxPayloadBytes = 1 << 20
			if mode == "large valid" {
				s.maxPayloadBytes = 4 << 20
			}
			j := row()
			d := payload()
			switch mode {
			case "encoded bound":
				j.Payload = string(bytes.Repeat([]byte("x"), s.storedLimit()+1))
			case "decoded bound":
				d.Data = make([]byte, s.maxPayloadBytes+1)
			case "envelope":
				d.Recipients = make([]string, 101)
			case "missing data":
				d.Data = nil
			case "bad recipient":
				d.Recipients = []string{"bad\r\nrecipient"}
			case "bad id":
				d.MessageID = ""
			case "bad JSON":
				j.Payload = "{"
			case "large valid":
				d.Data = bytes.Repeat([]byte("large MIME"), 300<<10)
			}
			if mode != "encoded bound" && mode != "bad JSON" {
				b, e := json.Marshal(d)
				must(t, e)
				j.Payload = string(b)
			}
			m.ExpectBegin()
			clockStep(m)
			m.ExpectQuery(`SELECT.*FOR UPDATE SKIP LOCKED`).WillReturnRows(result(j, "id"))
			m.ExpectQuery(`SELECT.*gomnium_mailer_jobs`).WillReturnRows(result(j))
			next := j
			if mode == "large valid" {
				next = processing()
				next.Payload = j.Payload
				next.Attempts = 1
			} else {
				terminal(&next, queue.Failed)
			}
			updateStep(m, next)
			m.ExpectCommit()
			c, e := s.Claim(t.Context(), 2*time.Minute, 5)
			must(t, e)
			if mode == "large valid" {
				if c == nil || !bytes.Equal(c.Delivery.Data, d.Data) {
					t.Fatal("valid larger payload lost")
				}
			} else if c != nil {
				t.Fatal("malformed payload reached a worker")
			}
		})
	}
}
