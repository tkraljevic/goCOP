package pravilocuvanja

// Testovi goCOP-ova pravila čuvanja, preneseni iz peers (N05-PR21) pod
// istim imenima; testovi jezgre rupa ostaju u peers, s probnim pravilom.

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"gocop/internal/db"
)

var (
	ctx           = context.Background()
	stalnoVrijeme = time.Date(2026, 10, 15, 8, 0, 0, 0, time.UTC)
)

// probnaBaza je goCOP-ova baza iz predloška, s tablicom rupe_pravilo
func probnaBaza(t *testing.T) *sql.DB {
	t.Helper()
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "gocop.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { baza.Close() })
	return baza
}

func TestPraviloCuvanja(t *testing.T) {
	rub := time.Date(2025, 10, 15, 0, 0, 0, 0, time.UTC)
	staro := praviloCuvanja{mjeseci: 12, pracene: []string{"a", "c"}, rub: rub}
	slucajevi := []struct {
		ime  string
		sada praviloCuvanja
		sire bool
	}{
		{"isto", staro, false},
		{"bez ograde", praviloCuvanja{pracene: []string{"a", "c"}}, true},
		{"dulje razdoblje", praviloCuvanja{mjeseci: 24, pracene: []string{"a", "c"}, rub: rub}, true},
		{"kraće razdoblje", praviloCuvanja{mjeseci: 6, pracene: []string{"a", "c"}, rub: rub}, false},
		{"nova letva", praviloCuvanja{mjeseci: 12, pracene: []string{"a", "b", "c"}, rub: rub}, true},
		{"maknuta letva", praviloCuvanja{mjeseci: 12, pracene: []string{"a"}, rub: rub}, false},
		{"rub dva dana unatrag", praviloCuvanja{mjeseci: 12, pracene: []string{"a", "c"}, rub: rub.AddDate(0, 0, -2)}, false},
		{"rub četiri dana unatrag", praviloCuvanja{mjeseci: 12, pracene: []string{"a", "c"}, rub: rub.Add(-tolerancijaRuba)}, false},
		{"rub deset dana unatrag", praviloCuvanja{mjeseci: 12, pracene: []string{"a", "c"}, rub: rub.AddDate(0, 0, -10)}, true},
		{"rub naprijed", praviloCuvanja{mjeseci: 12, pracene: []string{"a", "c"}, rub: rub.AddDate(0, 1, 0)}, false},
	}
	for _, sl := range slucajevi {
		if got := siriOd(staro, sl.sada); got != sl.sire {
			t.Errorf("%s: širi %v", sl.ime, got)
		}
	}
	if siriOd(praviloCuvanja{}, praviloCuvanja{mjeseci: 12, rub: rub}) {
		t.Error("bez ograde na ogradu nije širenje")
	}
	// rub se sprema najveći dosad, a nakon proširenja sadašnji
	ranije := praviloCuvanja{mjeseci: 12, rub: rub.AddDate(0, 0, -1)}
	if ranije.zapis(staro, false).rub != rub || ranije.zapis(staro, true).rub != ranije.rub || staro.zapis(ranije, false).rub != rub {
		t.Error("rub u zapisu pravila")
	}
}

func TestKanalOcitanja(t *testing.T) {
	for kanal, ocitanja := range map[string]bool{"": true, "ocitanja/16/2024": true, "dnevnici/16/2024": false, "prijave/3/2026": false, "ocitanjax/1/1": false} {
		if kanalOcitanja(kanal) != ocitanja {
			t.Errorf("%q: %v", kanal, !ocitanja)
		}
	}
}

func TestCitajPravilo(t *testing.T) {
	baza := probnaBaza(t)
	if _, zapisano, err := citajPravilo(ctx, baza); zapisano || err != nil {
		t.Errorf("bez retka: %v %v", zapisano, err)
	}
	upisi := func(pracene, rub string) {
		if _, err := baza.Exec(`INSERT INTO rupe_pravilo (id, mjeseci, pracene, rub, zapisano) VALUES (1, 12, ?, ?, ?)
			ON CONFLICT(id) DO UPDATE SET pracene = excluded.pracene, rub = excluded.rub`, pracene, rub, stalnoVrijeme); err != nil {
			t.Fatal(err)
		}
	}
	upisi(`["a","b"]`, "2025-10-15T08:00:00Z")
	if p, zapisano, err := citajPravilo(ctx, baza); !zapisano || err != nil || p.mjeseci != 12 || len(p.pracene) != 2 || !p.rub.Equal(stalnoVrijeme.AddDate(-1, 0, 0)) {
		t.Errorf("zapisano: %+v %v %v", p, zapisano, err)
	}
	upisi(`[]`, "")
	if p, _, err := citajPravilo(ctx, baza); err != nil || !p.rub.IsZero() {
		t.Errorf("bez ruba: %+v %v", p, err)
	}
	for _, los := range [][2]string{{`[]`, "jučer"}, {`nije json`, ""}} {
		upisi(los[0], los[1])
		if _, _, err := citajPravilo(ctx, baza); err == nil {
			t.Errorf("pokvaren zapis %v pročitan", los)
		}
	}
	if _, err := baza.Exec(`DROP TABLE rupe_pravilo`); err != nil {
		t.Fatal(err)
	}
	if _, _, err := citajPravilo(ctx, baza); err == nil {
		t.Error("tablica pravila ne postoji, a čitanje uspije")
	}
	if zapisRuba(time.Time{}) != "" || zapisRuba(time.Date(2025, 1, 2, 3, 4, 5, 0, time.FixedZone("CET", 3600))) != "2025-01-02T02:04:05Z" {
		t.Error("zapis ruba")
	}
}

// Novo čita rub ograde prije pravila, bez pravila i stanja ne ograđuje, a
// zapisano pravilo pročita isto kakvo je upisano
func TestNovo(t *testing.T) {
	if st := Novo(nil, nil).Sada(); st.Ograduje() || kaoPraviloCuvanja(st).rub != (time.Time{}) {
		t.Errorf("bez pravila i stanja: %+v", st)
	}
	var redom []string
	rub := stalnoVrijeme.AddDate(-1, 0, 0)
	p := Novo(func() (int, []string) { redom = append(redom, "pravilo"); return 12, []string{"station:a"} },
		func() (uint64, time.Time) { redom = append(redom, "stanje"); return 1, rub })
	sada := p.Sada()
	if len(redom) != 2 || redom[0] != "stanje" || !sada.Ograduje() || !kaoPraviloCuvanja(sada).rub.Equal(rub) {
		t.Errorf("redom %v, pravilo %+v", redom, sada)
	}
	if !p.PodOgradom("ocitanja/16/2024") || p.PodOgradom("dnevnici/16/2024") {
		t.Error("kanali pod ogradom")
	}
	sire := praviloCuvanja{mjeseci: 24, pracene: []string{"station:a"}, rub: rub}
	if !sire.ProsirenoOd(sada) || sada.ProsirenoOd(sire) {
		t.Error("prošireno")
	}
	if z := kaoPraviloCuvanja(praviloCuvanja{mjeseci: 12}.ZaZapis(sada, false)); !z.rub.Equal(rub) {
		t.Errorf("zapis: %+v", z)
	}

	baza := probnaBaza(t)
	tx, err := baza.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Upisi(ctx, tx, sada, stalnoVrijeme); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if st, zapisano, err := p.Procitaj(ctx, baza); !zapisano || err != nil || st.ProsirenoOd(sada) || sada.ProsirenoOd(st) {
		t.Errorf("pročitano: %+v %v %v", st, zapisano, err)
	}
}
