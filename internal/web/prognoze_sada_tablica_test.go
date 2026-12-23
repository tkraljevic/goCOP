package web

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"gocop/internal/models"
	"gocop/internal/plato"
	"gocop/internal/pomocnik"
	"gocop/internal/prognoza"
)

// Tablica „sada” letve Srednje: mjerni uređaj zdrav, u kvaru koji lanac
// uzima ili u kvaru koji je ručna oznaka izbacila tek poslije izdanja; uz
// to ručno očitanje ili ne; uređaj kasni 0 ili 3 h; Srednja je vrh lanca
// ili letva u sredini (Gornja → Srednja → Donja). Kvar koji program ne
// prepoznaje traje tri sata, bez oznake: uređaj tada vrijedi kao zdrav, a
// ručno ima prednost jer se od njega razlikuje više od 150 cm. Broj lanca daje pravi
// račun lanca nad istom bazom, a lanac i sito znaju za čekanje ručnog
// očitanja, kao u programu. Uređaj javlja pet minuta iza punog sata.
// Kvar koji lanac uzima traje 12 sati: toliko treba da ga prepoznavač nađe,
// a susjed ga ne potvrđuje. Takav vrh lanac pri izdavanju zaobilazi, pa
// izdanja nema i ti redovi postoje samo za letvu u sredini. Kvar koji je
// ručna oznaka izbacila traje tri sata: lanac ga je uzeo jer prepoznat nije
// bio. Gornja četiri sata prije izdanja naraste 30 cm, pa lanac Srednji koja
// kasni računa broj različit od mjerenja.
// Brojevi su izmišljeni: zdravo 120 cm (60 m³/s), kvar 1400 cm (700 m³/s),
// a protok lanca je pola vodostaja. Ručno uz zdrav uređaj, i prije kvara,
// je 123 cm, unutar točnosti uređaja, a usred kvara 130 cm. Ručno usred
// kvara se od uređaja razlikuje više od 150 cm, pa vrijednosti uređaja
// nakon njega čekaju novo ručno očitanje; ona prije njega i u istom
// trenutku su kvar. Ručno se upisuje
// poslije očitanja uređaja, osim u retku „ručno upisano prvo”: od dva
// očitanja u istom trenutku sito i lanac uzimaju prije upisano.

// rucnoTablice je trenutak ručnog očitanja prema zadnjem očitanju uređaja
// (zadnje) i početku kvara (kvarOd).
var rucnoTablice = map[string]func(zadnje, kvarOd time.Time) time.Time{
	"ranije u istom satu":                 func(z, _ time.Time) time.Time { return z.Add(-25 * time.Minute) },
	"ranije, bliže punom satu":            func(z, _ time.Time) time.Time { return z.Add(-7 * time.Minute) },
	"ranije, jednako daleko":              func(z, _ time.Time) time.Time { return z.Add(-10 * time.Minute) },
	"kasnije u istom satu":                func(z, _ time.Time) time.Time { return z.Add(15 * time.Minute) },
	"u isti trenutak":                     func(z, _ time.Time) time.Time { return z },
	"u isti trenutak, ručno upisano prvo": func(z, _ time.Time) time.Time { return z },
	"starije od kvara":                    func(_, k time.Time) time.Time { return k.Add(-3*time.Hour - 7*time.Minute) },
}

// redTablice je što stoji u „sada”: uređaj (zadnje očitanje uređaja),
// ručno, zdravo (zadnje zdravo očitanje prije kvara) ili lanac (broj
// lanca, nije izmjereno); i natpis uz njega kad je Srednja vrh lanca ili
// uređaj ne kasni (natpis) i kad je u sredini, a uređaj kasni 3 h
// (natpisKasni): "", izračunato, kvar, čeka ili razlika (prognoza polazi od
// očitanja uređaja: u kvaru, čeka ručno očitanje ili se ne slaže s ručnim)
// ili nije izmjereno.
type redTablice struct {
	uredjaj, rucno, sada, natpis, natpisKasni string
}

var tablicaSada = []redTablice{
	{"zdrav", "", "uređaj", "", "izračunato"},
	{"zdrav", "ranije u istom satu", "uređaj", "", "izračunato"},
	{"zdrav", "ranije, bliže punom satu", "ručno", "", "izračunato"},
	{"zdrav", "ranije, jednako daleko", "ručno", "", "izračunato"},
	{"zdrav", "kasnije u istom satu", "uređaj", "", "izračunato"},
	{"zdrav", "u isti trenutak", "uređaj", "", "izračunato"},
	{"zdrav", "u isti trenutak, ručno upisano prvo", "ručno", "", "izračunato"},
	{"zdrav", "starije od kvara", "uređaj", "", "izračunato"},
	{"kvar koji lanac uzima", "", "lanac", "nije izmjereno", "nije izmjereno"},
	{"kvar koji lanac uzima", "ranije u istom satu", "ručno", "čeka", "čeka"},
	{"kvar koji lanac uzima", "ranije, bliže punom satu", "ručno", "", "izračunato"},
	{"kvar koji lanac uzima", "ranije, jednako daleko", "ručno", "", "izračunato"},
	{"kvar koji lanac uzima", "kasnije u istom satu", "ručno", "kvar", "kvar"},
	{"kvar koji lanac uzima", "u isti trenutak", "ručno", "kvar", "kvar"},
	{"kvar koji lanac uzima", "u isti trenutak, ručno upisano prvo", "ručno", "", "izračunato"},
	{"kvar koji lanac uzima", "starije od kvara", "lanac", "nije izmjereno", "nije izmjereno"},
	{"kvar izbačen poslije izdanja", "", "zdravo", "kvar", "kvar"},
	{"kvar izbačen poslije izdanja", "ranije u istom satu", "ručno", "čeka", "čeka"},
	{"kvar izbačen poslije izdanja", "ranije, bliže punom satu", "ručno", "", "izračunato"},
	{"kvar izbačen poslije izdanja", "ranije, jednako daleko", "ručno", "", "izračunato"},
	{"kvar izbačen poslije izdanja", "kasnije u istom satu", "ručno", "kvar", "kvar"},
	{"kvar izbačen poslije izdanja", "u isti trenutak", "ručno", "kvar", "kvar"},
	{"kvar izbačen poslije izdanja", "u isti trenutak, ručno upisano prvo", "ručno", "", "izračunato"},
	{"kvar izbačen poslije izdanja", "starije od kvara", "zdravo", "kvar", "kvar"},
	{"kvar koji program ne prepoznaje", "ranije u istom satu", "ručno", "čeka", "čeka"},
	{"kvar koji program ne prepoznaje", "kasnije u istom satu", "ručno", "razlika", "razlika"},
	{"kvar koji program ne prepoznaje", "u isti trenutak", "ručno", "razlika", "razlika"},
	{"kvar koji program ne prepoznaje", "u isti trenutak, ručno upisano prvo", "ručno", "", "izračunato"},
}

// slucajTablice je složena Srednja jednog reda: broj lanca, sat izdanja i
// trenuci očitanja.
type slucajTablice struct {
	r                                        *rijekaSKvarom
	racun, rucnoCm                           float64
	izdano, zadnje, zdravo, kvarOd, rucnoKad time.Time
	prognoze                                 *CitacPrognoza // izdanje s trenutkom nastanka
	uredjaj                                  string         // stupac uređaja iz reda
}

// sloziTablicu upisuje očitanja reda, računa lanac i, za kvar izbačen
// poslije izdanja, tek onda stavlja ručnu oznaku kvara.
func sloziTablicu(t *testing.T, red redTablice, kasni time.Duration, sredina bool) slucajTablice {
	t.Helper()
	r := novaRijekaSKvarom(t)
	ctx := context.Background()
	pocetak := time.Now().UTC().Truncate(time.Hour).Add(-3 * time.Hour)
	s := slucajTablice{r: r, zadnje: pocetak.Add(-kasni + 5*time.Minute), uredjaj: red.uredjaj}
	kvarOd := s.zadnje.Add(-2 * time.Hour)
	switch red.uredjaj {
	case "zdrav":
		kvarOd = s.zadnje.Add(time.Hour) // nema kvara
	case "kvar koji lanac uzima":
		kvarOd = s.zadnje.Add(-12 * time.Hour)
	}
	s.kvarOd = kvarOd
	s.zdravo = kvarOd.Add(-time.Hour)
	s.rucnoCm = 130
	if red.uredjaj == "zdrav" || red.rucno == "starije od kvara" {
		s.rucnoCm = 123 // uz zdrav uređaj, unutar njegove točnosti
	}
	upisi := func(letva string, kad time.Time, cm int, q *float64, izvor string) {
		t.Helper()
		rd := &models.Reading{StationID: r.postaje[letva].ID.String(), MeasuredAt: kad, LevelCm: &cm, FlowM3s: q, Source: izvor}
		if izvor == models.ReadingSourceManual {
			rd.Quality, rd.VrstaBiljeske = models.PouzdaneKvalitete[0], models.PouzdaneVrsteRucnog[0]
		}
		if err := r.ocitanja.Create(ctx, rd); err != nil {
			t.Fatal(err)
		}
	}
	kadRucno, imaRucno := rucnoTablice[red.rucno]
	if imaRucno {
		s.rucnoKad = kadRucno(s.zadnje, kvarOd)
	}
	rucnoPrvo := red.rucno == "u isti trenutak, ručno upisano prvo"
	if imaRucno && rucnoPrvo {
		upisi("srednja", s.rucnoKad, int(s.rucnoCm), nil, models.ReadingSourceManual)
	}
	for kad := s.zadnje.Add(-71 * time.Hour); !kad.After(s.zadnje); kad = kad.Add(time.Hour) {
		cm := 120
		if !kad.Before(kvarOd) {
			cm = 1400
		}
		q := float64(cm) / 2
		upisi("srednja", kad, cm, &q, models.ReadingSourceImport)
	}
	for kad := pocetak.Add(-71*time.Hour + 5*time.Minute); !kad.After(pocetak.Add(5 * time.Minute)); kad = kad.Add(time.Hour) {
		gornja := 60
		if !kad.Before(pocetak.Add(-4 * time.Hour)) {
			gornja = 90
		}
		upisi("gornja", kad, gornja, nil, models.ReadingSourceImport)
		upisi("donja", kad, 80, nil, models.ReadingSourceImport)
	}
	if imaRucno && !rucnoPrvo {
		upisi("srednja", s.rucnoKad, int(s.rucnoCm), nil, models.ReadingSourceManual)
	}
	ceka := func(ctx context.Context, letva string) (models.CekanjeRucnog, error) {
		return r.ocitanja.CekanjeRucnog(ctx, letva, time.Now())
	}
	r.sito.SCekanjemRucnog(ceka)

	baza, err := prognoza.Otvori(filepath.Join(t.TempDir(), "prognoze.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = baza.Close() }) // privremena baza testa
	karika := func(letva, ulaz string) prognoza.Pojas {
		return prognoza.Pojas{Letva: letva, Velicina: "vodostaj", Od: -1000, Do: 3000, Rasap: 3,
			Ulazi: []prognoza.Ulaz{{Letva: ulaz, Velicina: "vodostaj", PomakH: 3, Sirina: 1, Nagib: 1}}}
	}
	pojasi := []prognoza.Pojas{karika("donja", "srednja")}
	if sredina {
		pojasi = append(pojasi, karika("srednja", "gornja"))
	}
	if err := prognoza.Spremi(baza, pojasi, "proba"); err != nil {
		t.Fatal(err)
	}
	o := &prognoza.Osvjezivac{Baza: baza, Ocitanja: r.baza, Kvarovi: plato.Novi(r.baza, nil, nil, nil),
		Najdalje: 12, Model: prognoza.ModelLanac, Iznova: true, CekanjeRucnog: ceka}
	ishod, err := o.Osvjezi(ctx)
	if err != nil {
		t.Fatal(err)
	}
	s.izdano = time.Unix(ishod.Sada*3600, 0).UTC()
	// Osvjezi zapis izdanja ne piše: zapisano je da je izdanje napravljeno
	// sad, a sva očitanja su upisana prije
	if _, err := baza.Exec(`INSERT INTO izdanja (izdano, verzija, nastalo) VALUES (?, 1, ?)`, ishod.Sada, time.Now().Unix()+1); err != nil {
		t.Fatal(err)
	}
	s.prognoze = &CitacPrognoza{db: baza}
	nadjen := false
	for _, iz := range ishod.Izdane {
		if iz.Letva == "srednja" && iz.Velicina == "vodostaj" && iz.Ciljni == ishod.Sada {
			s.racun, nadjen = iz.Vrijednost, true
		}
	}
	if !nadjen {
		t.Fatalf("lanac nije izdao Srednju: %+v", ishod.BezPrognoze)
	}
	if red.uredjaj == "kvar izbačen poslije izdanja" {
		if _, err := r.baza.Exec(`INSERT INTO kvarovi_uredjaja (id, letva, od, do_, razlog, oznacio, created_at, updated_at)
			VALUES ('o1', 'srednja', ?, NULL, 'plovak zapeo', 'Ana Anić', ?, ?)`, kvarOd.Truncate(time.Hour), s.izdano.Add(time.Hour), s.izdano.Add(time.Hour)); err != nil {
			t.Fatal(err)
		}
	}
	return s
}

// provjeriSito javlja kad sito o zadnjem očitanju uređaja ne kaže ono što
// red tvrdi: kvar koji lanac uzima je u kvaru, a ne izbačen; kvar s
// oznakom izbačen; zdravo ni jedno. Kad zadnji sat ima ručno s
// prednošću, pretpostavka se ne gleda.
func (s slucajTablice) provjeriSito(t *testing.T, uredjaj, rucno string) {
	t.Helper()
	if rucno == "ranije, bliže punom satu" || rucno == "ranije, jednako daleko" || rucno == "u isti trenutak, ručno upisano prvo" {
		return // zadnji sat je ručni, pa prepoznavač kvar ne mora naći; lanac polazi od ručnog
	}
	_, p, err := s.r.h.ocitanjaISito(context.Background(), s.r.postaje["srednja"], s.izdano.Add(-SadaUnatrag), s.izdano.Add(30*time.Minute))
	if err != nil || p == nil {
		t.Fatalf("sito: %v", err)
	}
	kad := s.zadnje.Add(-time.Hour) // sat prije zadnjeg: u zadnjem može biti ručno
	u, iz := p.UKvaru(kad), p.Izbaceno(kad)
	if uredjaj == "zdrav" && (u || iz) || uredjaj == "kvar koji lanac uzima" && (!u || iz) ||
		uredjaj == "kvar izbačen poslije izdanja" && !iz || uredjaj == "kvar koji program ne prepoznaje" && (u || iz) {
		t.Fatalf("proba ne pokazuje %s: u kvaru %v, izbačeno %v", uredjaj, u, iz)
	}
}

// ocekivanoSada je broj, vrijeme i protok koje red očekuje u „sada”.
func (s slucajTablice) ocekivanoSada(sada, natpis string) (cm float64, kad time.Time, q *float64) {
	pola := func(v float64) *float64 { x := v / 2; return &x }
	switch sada {
	case "uređaj":
		return 120, s.zadnje, pola(120)
	case "zdravo":
		return 120, s.zdravo, pola(120)
	case "ručno":
		if natpis == "" { // lanac je krenuo od ručnog: „sada” ostaje broj lanca, s protokom lanca
			return s.rucnoCm, s.rucnoKad, pola(s.racun)
		}
		return s.rucnoCm, s.rucnoKad, nil
	}
	return s.racun, time.Time{}, pola(s.racun)
}

func TestTablicaSada(t *testing.T) {
	for _, red := range tablicaSada {
		for _, kasni := range []time.Duration{0, 3 * time.Hour} {
			for _, sredina := range []bool{false, true} {
				if !sredina && vrhBezIzdanja(red, kasni) {
					continue
				}
				ime := fmt.Sprintf("%s/ručno %q/kasni %s/sredina %v", red.uredjaj, red.rucno, kasni, sredina)
				t.Run(ime, func(t *testing.T) {
					s := sloziTablicu(t, red, kasni, sredina)
					s.provjeriSito(t, red.uredjaj, red.rucno)
					natpis := red.natpis
					if sredina && kasni > 0 {
						natpis = red.natpisKasni
					}
					provjeriRedTablice(t, s, red.sada, natpis)
				})
			}
		}
	}
}

// vrhBezIzdanja javlja da Srednja kao vrh lanca u redu nema izdanja: kvar
// koji lanac uzima lanac pri izdavanju zaobilazi, a kad vrijednosti uređaja
// poslije ručnog očitanja čekaju novo ručno, a uređaj kasni 3 h, zadnje što
// lanac uzima je ručno, prestaro za izdanje.
func vrhBezIzdanja(red redTablice, kasni time.Duration) bool {
	return red.uredjaj == "kvar koji lanac uzima" || kasni > 0 && red.natpis == "čeka"
}

// provjeriRedTablice gleda broj, vrijeme i protok u „sada”, natpis uz
// njega, kretanje u Sažetku i polja alata.
func provjeriRedTablice(t *testing.T, s slucajTablice, sada, natpis string) {
	t.Helper()
	letve := []PregledLetve{{Letva: "srednja", Sada: map[string]float64{"vodostaj": s.racun, "protok": s.racun / 2}}}
	s.r.h.sadaIzdanja(context.Background(), s.r.postaje, letve, s.prognoze, s.izdano)
	l := letve[0]
	cm, kad, q := s.ocekivanoSada(sada, natpis)
	q0, imaQ := l.Sada["protok"]
	if l.Sada["vodostaj"] != cm || !l.SadaKad.Equal(kad) || imaQ != (q != nil) || q != nil && q0 != *q {
		t.Errorf("sada %v u %s, želim %g u %s s protokom %v (lanac %g)", l.Sada, l.SadaKad, cm, kad, q, s.racun)
	}

	zelim := ""
	switch natpis {
	case "izračunato":
		zelim = fmt.Sprintf("izračunato za %s: %s cm", s.izdano.In(models.Zagreb).Format("15:04"), brojHRf(s.racun, 0))
	case "kvar":
		zelim = fmt.Sprintf("prognoza polazi od %s cm, %s", brojHRf(s.racun, 0), BezMjerenjaKvar)
	case "čeka":
		zelim = fmt.Sprintf("prognoza polazi od %s cm, mjerni uređaj čeka ručno očitanje", brojHRf(s.racun, 0))
	case "razlika":
		zelim = fmt.Sprintf("prognoza polazi od %s cm, %s", brojHRf(s.racun, 0), BezMjerenjaRazlikaRucno)
	}
	if g := izracunatoZa(l, s.izdano); g != zelim {
		t.Errorf("natpis %q, želim %q", g, zelim)
	}
	zelimNaslov, zelimRazlog, zelimBez := "", "", ""
	if natpis == "nije izmjereno" {
		zelimNaslov, zelimRazlog, zelimBez = "nije izmjereno", kratkiRazlog(BezMjerenjaKvar), BezMjerenjaKvar
	}
	if naslov, razlog := bezMjerenjaNatpis(l); naslov != zelimNaslov || razlog != zelimRazlog || l.BezMjerenja != zelimBez {
		t.Errorf("bez mjerenja %q: %q, %q", l.BezMjerenja, naslov, razlog)
	}
	if zelimIz := razlogKvaraTablice(natpis); l.PolaziOdKvara != zelimIz {
		t.Errorf("polazi od kvara %q, želim %q", l.PolaziOdKvara, zelimIz)
	}
	// natpis o uređaju kad je u „sada” ručno, a uređaj u tom satu javlja
	// kvar; nikad uz polazak od kvara ni uz uređaj koji čeka ručno
	zelimUredjaj := ""
	if sada == "ručno" && (natpis == "" || natpis == "izračunato") && s.uredjaj != "zdrav" {
		zelimUredjaj = "mjerni uređaj javlja 1.400 cm, ne slaže se s ručnim očitanjem"
	}
	if l.UredjajNeSlaze != zelimUredjaj {
		t.Errorf("uz ručno %q, želim %q", l.UredjajNeSlaze, zelimUredjaj)
	}

	kraj := s.racun + 50
	opisane := make([]LetvaPrognoze, 1)
	opisiSada(opisane, letve, s.izdano)
	v := l.Sada["vodostaj"]
	opisane[0].SadaCmV, opisane[0].Dani = &v, []CelijaDana{{CmV: &kraj}}
	zelimKretanje := "—"
	if razlogKvaraTablice(natpis) == "" && natpis != "nije izmjereno" {
		zelimKretanje = postajaSazetka{Sada: &cm, Dani: []*float64{&kraj}}.kretanje()
	}
	if g := postajaIzLetve(opisane[0]).kretanje(); g != zelimKretanje {
		t.Errorf("kretanje %q, želim %q", g, zelimKretanje)
	}

	provjeriAlatTablice(t, s, l, natpis, cm, kad, q)
}

// provjeriAlatTablice gleda „sada” kako ga dobiva pomoćnik.
func provjeriAlatTablice(t *testing.T, s slucajTablice, l PregledLetve, natpis string, cm float64, kad time.Time, q *float64) {
	t.Helper()
	out := pomocnik.IzdanjeLetve{Izdanje: pomocnik.Izdanje{Izdano: s.izdano}}
	PrognozePomocnika{}.letvaIzdanja(&out, l, nizoviIzdanja{}, nil)
	jednako := func(a, b *float64) bool { return a == nil && b == nil || a != nil && b != nil && *a == *b }
	racun := &s.racun
	if natpis == "" {
		racun = nil
	}
	sadaCm, sadaQ, bez := &cm, q, ""
	if natpis == "nije izmjereno" {
		sadaCm, sadaQ, bez = nil, nil, BezMjerenjaKvar
	}
	izKvara := razlogKvaraTablice(natpis)
	imaKad := natpis == "izračunato" || izKvara != "" || bez == "" && izmjerenoKad(PregledLetve{SadaKad: kad}, s.izdano) != ""
	if !jednako(out.SadaCm, sadaCm) || !jednako(out.SadaQ, sadaQ) || !jednako(out.SadaRacun, racun) ||
		out.BezMjerenja != bez || out.RacunIzKvara != izKvara || (out.SadaKad != nil) != imaKad ||
		imaKad && !out.SadaKad.Equal(kad) {
		t.Errorf("alat: sada %v, protok %v, lanac %v, bez %q, iz kvara %q, kad %v", vr(out.SadaCm), vr(out.SadaQ),
			vr(out.SadaRacun), out.BezMjerenja, out.RacunIzKvara, out.SadaKad)
	}
}

// razlogKvaraTablice je razlog polaska od kvara za natpis reda; prazno kad
// lanac ne polazi od kvara.
func razlogKvaraTablice(natpis string) string {
	switch natpis {
	case "kvar":
		return BezMjerenjaKvar
	case "čeka":
		return BezMjerenjaCekaRucno
	case "razlika":
		return BezMjerenjaRazlikaRucno
	}
	return ""
}

// vr je vrijednost za poruku testa: "nil" ili broj
func vr(x *float64) string {
	if x == nil {
		return "nil"
	}
	return fmt.Sprint(*x)
}

// Lanac je krenuo od kvara kad mu je broj bliži očitanju uređaja iz kvara
// nego mjerenju u „sada”. Od jednako bliskih uzima se najkasnije, kojim god
// redom očitanja stižu, a ručno očitanje nikad nije očitanje iz kvara, ni
// kad je u satu koji je sito izbacilo.
func TestLanacIzKvaraOdabir(t *testing.T) {
	red := redTablice{uredjaj: "kvar izbačen poslije izdanja", rucno: "ranije u istom satu"}
	s := sloziTablicu(t, red, 0, false)
	sva, p, err := s.r.h.ocitanjaISito(context.Background(), s.r.postaje["srednja"], s.izdano.Add(-SadaUnatrag), s.izdano.Add(30*time.Minute))
	if err != nil || p == nil || !p.Izbaceno(s.rucnoKad) {
		t.Fatalf("proba: sito %v, ručno u izbačenom satu %v", err, p != nil && p.Izbaceno(s.rucnoKad))
	}
	obrnuto := slices.Clone(sva)
	slices.Reverse(obrnuto)
	for _, redom := range [][]models.Reading{sva, obrnuto} {
		if x := lanacIzKvara(redom, *p, 1400, 120); x == nil || !x.MeasuredAt.Equal(s.zadnje) {
			t.Errorf("polazi od %+v, želim zadnje očitanje iz kvara u %s", x, s.zadnje)
		}
	}
	if x := lanacIzKvara(sva, *p, 131, 120); x != nil {
		t.Errorf("lanac 131 cm polazi od %+v: ručno nije kvar, a 1400 je dalje od mjerenja", x)
	}
}

// Očitanje uređaja bez vodostaja (samo protok) ne istiskuje ručno u istom
// satu, ni kad je bliže punom satu.
func TestPrednostUSatuBezVodostaja(t *testing.T) {
	sat := time.Date(2026, 10, 12, 11, 0, 0, 0, models.Zagreb)
	cm, q := 125, 60.0
	rs := []models.Reading{
		{MeasuredAt: sat, FlowM3s: &q, Source: models.ReadingSourceImport},
		{MeasuredAt: sat.Add(10 * time.Minute), LevelCm: &cm, Source: models.ReadingSourceManual},
	}
	if out := prednostUSatuSRucnim(rs, nil); len(out) != 1 || out[0].Source != models.ReadingSourceManual {
		t.Errorf("u satu ostaje %+v, želim ručno", out)
	}
}
