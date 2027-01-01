package db

import (
	"errors"
	"fmt"
	"path/filepath"
	"testing"
)

// Upis lista u dnevnik kojeg nema pada na stranom ključu; druga greška baze
// i greška izvan baze to nisu
func TestBezRoditelja(t *testing.T) {
	baza, err := BazaIzPredloska(filepath.Join(t.TempDir(), "gocop.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := baza.Close(); err != nil {
			t.Error(err)
		}
	})
	_, bezDnevnika := baza.Exec(`INSERT INTO journal_sheets (id, journal_id, date, created_at, updated_at) VALUES ('l-1', 'nema', '2026-03-02', '2026-03-02', '2026-03-02')`)
	if bezDnevnika == nil || !BezRoditelja(fmt.Errorf("upis lista: %w", bezDnevnika)) {
		t.Errorf("list bez dnevnika: %v", bezDnevnika)
	}
	_, bezTablice := baza.Exec(`INSERT INTO nema_je (id) VALUES (1)`)
	if bezTablice == nil || BezRoditelja(bezTablice) || BezRoditelja(errors.New("disk je pun")) || BezRoditelja(nil) {
		t.Errorf("druge greške nisu nedostatak roditelja: %v", bezTablice)
	}
}
