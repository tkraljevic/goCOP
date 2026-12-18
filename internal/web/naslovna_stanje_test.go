package web

import (
	"context"
	"testing"
	"time"

	"gocop/internal/models"
	"gocop/internal/service"
)

// Sektor u obrani je redak s plohom faze, dežurnim i dionicama u obrani, a
// sektori u preventivnoj obrani stoje zajedno u jednom retku; gost ne vidi
// ime dežurnog
func TestKarticaStanjaObrane(t *testing.T) {
	stanja := []service.StanjeObrane{
		{Sektor: "A", Stadij: models.PhaseNormal},
		{Sektor: "B", Stadij: models.PhasePrep, Dezurni: "Pero Proba", DionicaUObr: 3, Dnevnik: &models.Journal{ID: "dn-1"}},
		{Sektor: "C", Stadij: models.PhaseNormal, Dnevnik: &models.Journal{ID: "dn-2"}},
		{Sektor: "D", Stadij: models.PhaseNormal},
	}
	k := karticaStanjaObrane(stanja, map[string]string{"B": "Sektor B — Dunav i donja Drava"}, true, true)
	if len(k.Redovi) != 3 {
		t.Fatalf("redovi: %+v", k.Redovi)
	}
	b := k.Redovi[0]
	if b.Glavno != "Sektor B · Dunav i donja Drava" || b.Istaknuto != models.PhasePrep.PillClass() || b.Vrijednost != models.PhasePrep.Label() ||
		b.Sporedno != "dežurni Pero Proba · 3 dionice u obrani" || b.URL != "/dnevnici/dn-1" || !b.Hitno {
		t.Errorf("sektor u obrani: %+v", b)
	}
	if c := k.Redovi[1]; c.Glavno != "Sektor C" || c.Istaknuto != "" || c.Sporedno != "nitko ne dežura" {
		t.Errorf("otvoren dnevnik bez proglašene obrane: %+v", c)
	}
	if m := k.Redovi[2]; m.Glavno != "Sektori A, D" || m.Vrijednost != "preventivna obrana" || m.Sporedno != "nema dežurstva" {
		t.Errorf("sektori u preventivnoj obrani: %+v", m)
	}
	if bez := karticaStanjaObrane(stanja[1:2], nil, false, true); bez.Redovi[0].URL != "" || bez.Redovi[0].Glavno != "Sektor B" {
		t.Errorf("bez prava na dnevnike i bez imena: %+v", bez.Redovi[0])
	}
	if gost := karticaStanjaObrane(stanja[1:2], nil, false, false); gost.Redovi[0].Sporedno != "dežurstvo traje · 3 dionice u obrani" {
		t.Errorf("gost bez imena dežurnog: %+v", gost.Redovi[0])
	}
	if jedan := karticaStanjaObrane(stanja[:1], nil, true, true); jedan.Redovi[0].Glavno != "Sektor A" {
		t.Errorf("jedan mirni sektor: %+v", jedan.Redovi[0])
	}
	if prazna := karticaStanjaObrane(nil, nil, true, true); prazna.Prazno == nil || prazna.Prazno.Vrsta != PraznoNedostupno {
		t.Errorf("bez stanja: %+v", prazna)
	}
}

// Događanja: vrijeme kratko, tekst i tko u sporednom retku; važno je hitno
func TestKarticaDogadjanja(t *testing.T) {
	sad := time.Date(2026, 11, 2, 10, 0, 0, 0, models.Zagreb)
	zid := []service.Dogadjaj{
		{Modul: "dnevnici", Naslov: "Proglašeno pripremno stanje", Tekst: "akt 12/2026", Kad: sad.Add(-4 * time.Hour), Link: "/akti/1", Vazno: true},
		{Modul: "vodostaji", Naslov: "Upisano očitanje", Tko: "Pero Proba", Kad: sad.AddDate(0, 0, -1)},
		{Modul: "vodostaji", Naslov: "Starije", Kad: sad.AddDate(0, 0, -3)},
	}
	k := karticaDogadjanja(zid, nil, sad)
	if len(k.Redovi) != 3 || k.Redovi[0].Sporedno != "danas 06:00 · akt 12/2026" || !k.Redovi[0].Hitno || k.Redovi[0].URL != "/akti/1" ||
		k.Redovi[1].Sporedno != "jučer 10:00 · Pero Proba" || k.Redovi[2].Sporedno != "30. 10. 10:00" {
		t.Errorf("redovi: %+v", k.Redovi)
	}
	if k.Redovi[0].Ikona == "" {
		t.Error("redak bez ikone modula")
	}
	if k.Redovi[1].Ponisteno != "" {
		t.Errorf("zapis koji vrijedi je precrtan: %+v", k.Redovi[1])
	}
	// obrisano očitanje ostaje, precrtano, a ispod piše kad i tko
	obrisano := service.Dogadjaj{Modul: "ocitanja", Naslov: "Očitanje iznad praga", Tekst: "Primjerovo: +520 cm", Kad: sad.Add(-2 * time.Hour),
		Ponisteno: &service.Ponistenje{Sto: "Očitanje obrisano", Kad: sad.Add(-time.Hour), Tko: "Ivo Ivić"}}
	if r := karticaDogadjanja([]service.Dogadjaj{obrisano}, nil, sad).Redovi[0]; r.Ponisteno != "Očitanje obrisano 2. 11. u 09:00 · Ivo Ivić" ||
		r.Glavno != "Očitanje iznad praga" || r.Hitno {
		t.Errorf("obrisano očitanje: %+v", r)
	}
	if p := karticaDogadjanja(nil, nil, sad); p.Prazno == nil || p.Prazno.Vrsta != PraznoCeka {
		t.Errorf("prazna: %+v", p)
	}
	if kadNaslovne(time.Time{}, sad) != "" {
		t.Error("prazno vrijeme")
	}
}

// Očitanje iznad praga letve koja je upravo u kartici Vodostaji ne stoji
// još jednom u kartici Događanja; kad letva izađe iz Vodostaja, opet se vidi
// (prijava #19)
func TestDogadjanjaBezLetveIzVodostaja(t *testing.T) {
	sad := time.Now()
	admin := dozvoleNaslovne(true)
	zid := []service.Dogadjaj{
		{Modul: "ocitanja", Naslov: "Očitanje iznad praga", Tekst: "Primjerovo", Kad: sad.Add(-time.Hour), Letva: "l1"},
		{Modul: "dnevnici", Naslov: "Proglašeno pripremno stanje", Kad: sad.Add(-2 * time.Hour)},
	}
	letve := []models.GaugeSummary{{StationID: "l1", Name: "Primjerovo", Phase: models.PhasePrep, Latest: &models.Reading{LevelCm: cmNaslovne(100), MeasuredAt: sad}}}
	h := &DashboardHandler{izvori: IzvoriNaslovne{Letve: func(context.Context) ([]models.GaugeSummary, error) { return letve, nil }}}

	u := h.letveUVodostajima(context.Background(), admin, sad)()
	if k := karticaDogadjanja(zid, u, sad); len(k.Redovi) != 1 || k.Redovi[0].Glavno != "Proglašeno pripremno stanje" {
		t.Errorf("letva je u Vodostajima, a očitanje je i u Događanjima: %+v", k.Redovi)
	}
	// obrisano očitanje ostaje precrtano i kad je letva u Vodostajima
	obrisano := zid[0]
	obrisano.Ponisteno = &service.Ponistenje{Sto: "Očitanje obrisano", Kad: sad}
	if k := karticaDogadjanja([]service.Dogadjaj{obrisano}, u, sad); len(k.Redovi) != 1 {
		t.Errorf("obrisano očitanje: %+v", k.Redovi)
	}

	// letva je pala ispod praga i izašla iz Vodostaja
	letve[0].Phase = models.PhaseNormal
	h.pamcenje.letve = nil
	u = h.letveUVodostajima(context.Background(), admin, sad)()
	if k := karticaDogadjanja(zid, u, sad); len(k.Redovi) != 2 || k.Redovi[0].Glavno != "Očitanje iznad praga" {
		t.Errorf("letva nije u Vodostajima, a očitanja nema u Događanjima: %+v", k.Redovi)
	}

	// stranica bez kartice Vodostaji ne zna letve
	if (&DashboardViewData{}).uVodostajima() != nil {
		t.Error("bez kartice Vodostaji")
	}
	// tko nema karticu Događanja ne čeka pregled letava
	if u := h.letveUVodostajima(context.Background(), dozvoleNaslovne(false, models.RoleOperator), sad)(); u != nil {
		t.Errorf("bez kartice Događanja: %v", u)
	}
}

// Spor pregled letava ne drži Naslovnu: Događanja ga čekaju najviše
// rokVodostaja i onda ništa ne preskaču; panic u pregledu ne ruši program
func TestDogadjanjaNeCekajuSporPregled(t *testing.T) {
	sad := time.Now()
	admin := dozvoleNaslovne(true)
	staro := rokVodostaja
	rokVodostaja = 20 * time.Millisecond
	t.Cleanup(func() { rokVodostaja = staro })

	pusti := make(chan struct{})
	defer close(pusti)
	h := &DashboardHandler{izvori: IzvoriNaslovne{Letve: func(context.Context) ([]models.GaugeSummary, error) {
		<-pusti
		return nil, nil
	}}}
	pocetak := time.Now()
	if u := h.letveUVodostajima(context.Background(), admin, sad)(); u != nil {
		t.Errorf("spor pregled: %v", u)
	}
	if d := time.Since(pocetak); d > time.Second {
		t.Errorf("čekalo se %v", d)
	}

	h = &DashboardHandler{izvori: IzvoriNaslovne{Letve: func(context.Context) ([]models.GaugeSummary, error) {
		panic("kvar pregleda")
	}}}
	if u := h.letveUVodostajima(context.Background(), admin, sad)(); u != nil {
		t.Errorf("panic u pregledu: %v", u)
	}
}
