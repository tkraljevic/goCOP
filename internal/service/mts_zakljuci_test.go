package service

import (
	"fmt"
	"maps"
	"math/rand/v2"
	"reflect"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
	"gocop/internal/repository"
)

// Zaključenje koje se ne smije ili ne može provesti javlja grešku, a
// inventura ostaje nacrt bez usklađenja. Već zaključena inventura ostaje
// kakva jest.
func TestMtsZakljucivanjeOdbija(t *testing.T) {
	s, sk, ctx, u, uprava, baza := pripremiMtsIBazu(t)
	dan := pocetakDana(time.Now().In(models.Zagreb)).AddDate(0, 0, -3)
	if _, err := s.Provedi(ctx, u, uprava, Zahvat{Vrsta: models.PrometPocetno, SkladisteID: sk.ID, VrstaID: "lopata",
		Kolicina: 46, Datum: dan.AddDate(0, 0, -5)}); err != nil {
		t.Fatal(err)
	}
	p, err := s.PredlozakPopisa(ctx, sk.ID, dan)
	if err != nil {
		t.Fatal(err)
	}
	postaviPrebrojano(t, p, "lopata", models.OblikOsnovni, 44)
	if err := s.SpremiPopis(ctx, u, uprava, p); err != nil {
		t.Fatal(err)
	}
	exec := func(q string) {
		t.Helper()
		if _, err := baza.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	mora := func(sto string, err error, dio string) {
		t.Helper()
		if err == nil || !strings.Contains(err.Error(), dio) {
			t.Errorf("%s: %v, a mora javiti %q", sto, err, dio)
		}
		if cur, _ := s.repo.GetPopis(ctx, p.ID); cur != nil && cur.Zakljucen() {
			t.Fatalf("%s: inventura je zaključena", sto)
		}
		if x := uskladjenjaVrste(t, s, p.ID, "lopata"); len(x) != 0 {
			t.Errorf("%s: upisana su usklađenja %+v", sto, x)
		}
	}

	mora("nepoznata", s.ZakljuciPopis(ctx, u, uprava, "nema-je"), "nije pronađen")
	mora("bez prijave", s.ZakljuciPopis(ctx, nil, uprava, p.ID), "skladištar ili uprava branjenog područja i sektora")
	mora("bez ovlasti", s.ZakljuciPopis(ctx, u, nil, p.ID), "skladištar ili uprava branjenog područja i sektora")

	// knjižno stanje se ne da pročitati
	exec(`ALTER TABLE mts_vrste RENAME COLUMN napomena TO napomena_drugo`)
	mora("knjižno stanje", s.ZakljuciPopis(ctx, u, uprava, p.ID), "napomena")
	exec(`ALTER TABLE mts_vrste RENAME COLUMN napomena_drugo TO napomena`)

	// usklađenja se ne daju upisati
	exec(`CREATE TRIGGER bez_prometa BEFORE INSERT ON mts_promet BEGIN SELECT RAISE(ABORT, 'promet zaključan'); END`)
	mora("upis usklađenja", s.ZakljuciPopis(ctx, u, uprava, p.ID), "promet zaključan")
	exec(`DROP TRIGGER bez_prometa`)

	// inventure se ne daju pročitati
	exec(`ALTER TABLE mts_popisi RENAME TO mts_popisi_drugo`)
	if err := s.ZakljuciPopis(ctx, u, uprava, p.ID); err == nil {
		t.Error("zaključenje bez inventura je prošlo")
	}
	exec(`ALTER TABLE mts_popisi_drugo RENAME TO mts_popisi`)

	// zaključena ostaje kakva jest: drugo zaključenje ne upisuje ništa
	if err := s.ZakljuciPopis(ctx, u, uprava, p.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.ZakljuciPopis(ctx, u, uprava, p.ID); err != nil {
		t.Errorf("drugo zaključenje: %v", err)
	}
	if x := uskladjenjaVrste(t, s, p.ID, "lopata"); len(x) != 1 || x[0].Kolicina != -2 {
		t.Errorf("usklađenja poslije drugog zaključenja: %+v", x)
	}

	// prazan popis se ne zaključuje: skladište bez ičega, ništa prebrojano
	prazno := &models.Skladiste{Sektor: "B", AreaID: 34, Naziv: "Skladište Bilje", Aktivno: true}
	if err := s.SpremiSkladiste(ctx, uprava, prazno); err != nil {
		t.Fatal(err)
	}
	q, err := s.PredlozakPopisa(ctx, prazno.ID, dan)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SpremiPopis(ctx, u, uprava, q); err != nil {
		t.Fatal(err)
	}
	if err := s.ZakljuciPopis(ctx, u, uprava, q.ID); err == nil || !strings.Contains(err.Error(), "Prazna inventura") {
		t.Errorf("prazan popis: %v", err)
	}
}

// Inventura u kojoj je sve nula zaključuje se samo kad na njezin dan ničega nema
// više od nule, a nečega ima manje, i kad poslije nje ni danas ničega nema.
// Inače poruka kaže što napraviti.
func TestPraznaInventura(t *testing.T) {
	dan := time.Date(2026, 12, 18, 0, 0, 0, 0, models.Zagreb)
	vrste := []models.VrstaSredstva{{ID: "vrece", Naziv: "Vreće", Jedinica: "kom", Oblici: praznoINapunjeno()}, {ID: "lopata", Naziv: "Lopata", Jedinica: "kom"},
		{ID: "uze", Naziv: "Uže", Jedinica: "m"}, {ID: "stara", Naziv: "Stara vrsta", Jedinica: "kom"}}
	stanje := func(vrsta, oblik string, k float64) models.Stanje {
		return models.Stanje{VrstaID: vrsta, Oblik: oblik, Kolicina: k}
	}
	const (
		prazno, napunjeno, neispravno = models.OblikPrazno, models.OblikPunjeno, models.OblikNeispravno
		upisi                         = "Prazna inventura se ne zaključuje: upiši prebrojano stanje."
		josIma                        = "Prazna inventura se ne zaključuje jer po knjizi u skladištu još ima: "
		akoNema                       = ". Upiši koliko je prebrojano. Ako u skladištu stvarno nema ničega, "
		otpisiPa                      = akoNema + "prvo otpiši što po knjizi još ima, pa inventuru zaključi ponovno."
		samoOtpisi                    = akoNema + "otpiši što po knjizi još ima. Kad je stanje nula, inventuru ne treba zaključiti."
		naDanSe                       = "Prazna inventura na dan 18. 12. 2026. se ne zaključuje jer po knjizi "
		biBilo                        = "Prazna inventura na dan 18. 12. 2026. se ne zaključuje jer bi po njoj danas u skladištu bilo: "
		promijenilo                   = ". Stanje se od toga dana promijenilo: upiši koliko je tada prebrojano ili napravi inventuru na današnji dan."
		danasNula                     = ". Stanje se od toga dana promijenilo: danas je po knjizi nula. Ako u skladištu stvarno nema ničega, inventuru ne treba zaključiti."
	)
	for _, sl := range []struct {
		ime         string
		dana        int // koliko je dana prošlo od dana inventure
		naDan, sada []models.Stanje
		poruka      string // prazno: zaključuje se
	}{
		{"knjiga bez ičega", 0, nil, nil, upisi},
		{"roba stigla poslije, minusa nema", 3, nil, []models.Stanje{stanje("lopata", "", 5)}, upisi},
		{"samo minus", 0, []models.Stanje{stanje("vrece", prazno, -20)}, []models.Stanje{stanje("vrece", prazno, -20)}, ""},
		{"samo minus, raniji dan", 3, []models.Stanje{stanje("vrece", prazno, -20)}, []models.Stanje{stanje("vrece", prazno, -20)}, ""},
		{"minus koji je poslije nestao", 3, []models.Stanje{stanje("vrece", prazno, -20)}, nil, biBilo + "Vreće (prazno) 20 kom" + danasNula},
		{"neispravno koje je poslije nestalo", 3, []models.Stanje{stanje("vrece", neispravno, -5)}, nil, biBilo + "Vreće (neispravno) 5 kom" + danasNula},
		{"minus koji se poslije smanjio", 3, []models.Stanje{stanje("lopata", "", -20)}, []models.Stanje{stanje("lopata", "", -5)}, biBilo + "Lopata 15 kom" + promijenilo},
		{"minus koji je poslije porastao", 3, []models.Stanje{stanje("lopata", "", -20)}, []models.Stanje{stanje("lopata", "", -35)}, biBilo + "Lopata -15 kom" + promijenilo},
		{"minus druge vrste nastao poslije", 3, []models.Stanje{stanje("lopata", "", -20)}, []models.Stanje{stanje("lopata", "", -20), stanje("uze", "", -4)}, biBilo + "Uže -4 m" + promijenilo},
		{"otpis ne bi bio dovoljan", 3, []models.Stanje{stanje("vrece", prazno, -20), stanje("vrece", napunjeno, 30)}, []models.Stanje{stanje("vrece", prazno, 0), stanje("vrece", napunjeno, 30)},
			naDanSe + "toga dana u skladištu ima: Vreće (napunjeno) 30 kom" + promijenilo},
		{"ukupno nula", 0, []models.Stanje{stanje("vrece", prazno, -30), stanje("vrece", napunjeno, 30)}, []models.Stanje{stanje("vrece", prazno, -30), stanje("vrece", napunjeno, 30)},
			josIma + "Vreće (napunjeno) 30 kom" + otpisiPa},
		{"minus jedne vrste, roba druge", 0, []models.Stanje{stanje("vrece", prazno, -20), stanje("lopata", "", 12)}, []models.Stanje{stanje("vrece", prazno, -20), stanje("lopata", "", 12)},
			josIma + "Lopata 12 kom" + otpisiPa},
		{"neispravno, raniji dan", 3, []models.Stanje{stanje("vrece", prazno, -20), stanje("vrece", neispravno, 1.5)}, []models.Stanje{stanje("vrece", prazno, -20), stanje("vrece", neispravno, 1.5)},
			josIma + "Vreće (neispravno) 1,5 kom" + strings.Replace(otpisiPa, "još ima,", "još ima s datumom 18. 12. 2026.,", 1)},
		{"puno skladište", 0, []models.Stanje{stanje("vrece", prazno, 1200), stanje("vrece", napunjeno, 2), stanje("lopata", "", 3), stanje("uze", "", 4)},
			[]models.Stanje{stanje("vrece", prazno, 1200), stanje("vrece", napunjeno, 2), stanje("lopata", "", 3), stanje("uze", "", 4)},
			josIma + "Vreće (prazno) 1\u00a0200 kom, Vreće (napunjeno) 2 kom, Lopata 3 kom i drugo" + samoOtpisi},
		{"minus, a roba stigla poslije", 3, []models.Stanje{stanje("lopata", "", -20)}, []models.Stanje{stanje("lopata", "", 80)}, naDanSe + "danas u skladištu ima: Lopata 80 kom" + promijenilo},
		{"roba poslije otišla", 3, []models.Stanje{stanje("vrece", prazno, -20), stanje("vrece", napunjeno, 20)}, []models.Stanje{stanje("vrece", prazno, -20), stanje("vrece", napunjeno, 0)},
			naDanSe + "toga dana u skladištu ima: Vreće (napunjeno) 20 kom" + promijenilo},
	} {
		p := praznaInventura{dan: dan, danas: dan.AddDate(0, 0, sl.dana).Add(10 * time.Hour), naDan: slozi(vrste, sl.naDan), sada: slozi(vrste, sl.sada)}
		poruka := ""
		if err := p.provjeri(); err != nil {
			poruka = err.Error()
		}
		if poruka != sl.poruka {
			t.Errorf("%s:\n%q\nočekivano:\n%q", sl.ime, poruka, sl.poruka)
		}
	}
}

// uzPlusIMinus je skladište u kojem po knjizi ima prazno -30 i napunjeno 30:
// ista su prazna otpisana dvaput, a napunjene doista stoje u skladištu
func uzPlusIMinus(t *testing.T, r *racunalo, dan time.Time) string {
	t.Helper()
	id := vrsteZaPodjelu(t, r, praznoINapunjeno())[1]
	r.zahvat(t, r.sk, Zahvat{Vrsta: models.PrometPrimka, VrstaID: id, Oblik: models.OblikPrazno, Kolicina: 60, Datum: dan})
	r.zahvat(t, r.sk, Zahvat{Vrsta: models.PrometPunjenje, VrstaID: id, Kolicina: 30, Datum: dan})
	r.zahvat(t, r.sk, Zahvat{Vrsta: models.PrometOtpis, VrstaID: id, Oblik: models.OblikPrazno, Kolicina: 30, Datum: dan})
	moraProci(t, r.s.repo.SavePromet(r.ctx, []models.Promet{{Datum: dan, VrstaID: id, Oblik: models.OblikPrazno, Kolicina: -30, Vrsta: models.PrometOtpis, Sektor: "B", SkladisteID: r.sk.ID}}))
	r.moraStajati(t, "plus i minus", r.sk, id, map[string]float64{models.OblikPrazno: -30, models.OblikPunjeno: 30})
	return id
}

// Prazna inventura ne briše 30 napunjenih zato što je praznih isto toliko u
// minusu. Kad je skladište doista prazno, put iz poruke dovede do nule.
func TestMtsPraznaInventuraNeBriseRobu(t *testing.T) {
	danas := pocetakDana(time.Now().In(models.Zagreb))
	for _, dana := range []int{0, 4} {
		dan := danas.AddDate(0, 0, -dana)
		r := novoRacunalo(t, "ured")
		nacrt := r.inventura(t, r.sk, "lopata", dan, nil) // spremljen dok je skladište bilo prazno
		id := uzPlusIMinus(t, r, dan)
		err := r.s.ZakljuciPopis(r.ctx, r.u, r.prava, nacrt.ID)
		if err == nil || !strings.Contains(err.Error(), "još ima: Probne vreće (napunjeno) 30 kom.") {
			t.Errorf("prije %d dana: %v", dana, err)
		}
		r.moraStajati(t, "odbijeno", r.sk, id, map[string]float64{models.OblikPrazno: -30, models.OblikPunjeno: 30})
		if p, err := r.s.Popis(r.ctx, nacrt.ID); err != nil || p.Zakljucen() {
			t.Fatalf("inventura je zaključena: %+v, %v", p, err)
		}
		r.zahvat(t, r.sk, Zahvat{Vrsta: models.PrometOtpis, VrstaID: id, Oblik: models.OblikPunjeno, Kolicina: 30, Datum: dan})
		moraProci(t, r.s.ZakljuciPopis(r.ctx, r.u, r.prava, nacrt.ID))
		r.moraStajati(t, "poslije otpisa i zaključenja", r.sk, id, map[string]float64{})
	}
}

// Otpis upisan s danom prije primke: na dan između njih knjiga ima manje od
// nule, a danas nulu. Prazna inventura na taj dan upisala bi robu koje nema.
func TestMtsPraznaInventuraNeStvaraRobu(t *testing.T) {
	r := novoRacunalo(t, "ured")
	danas := pocetakDana(time.Now().In(models.Zagreb))
	r.zahvat(t, r.sk, Zahvat{Vrsta: models.PrometPrimka, VrstaID: "lopata", Kolicina: 20, Datum: danas.AddDate(0, 0, -2)})
	r.zahvat(t, r.sk, Zahvat{Vrsta: models.PrometOtpis, VrstaID: "lopata", Kolicina: 20, Datum: danas.AddDate(0, 0, -10)})
	p := r.inventura(t, r.sk, "lopata", danas.AddDate(0, 0, -5), map[string]float64{models.OblikOsnovni: 0})
	err := r.s.ZakljuciPopis(r.ctx, r.u, r.prava, p.ID)
	if err == nil || !strings.Contains(err.Error(), "jer bi po njoj danas u skladištu bilo: ") || !strings.Contains(err.Error(), "danas je po knjizi nula") {
		t.Errorf("prazna inventura na dan s minusom: %v", err)
	}
	r.moraStajati(t, "odbijeno", r.sk, "lopata", map[string]float64{})
}

// Nacrt u kojem je upisana samo potreba za nabavom isto je prazna inventura
func TestMtsPotrebaNijePrebrojano(t *testing.T) {
	r := novoRacunalo(t, "ured")
	danas := pocetakDana(time.Now().In(models.Zagreb))
	r.zahvat(t, r.sk, Zahvat{Vrsta: models.PrometPrimka, VrstaID: "lopata", Kolicina: 7})
	p := &models.Popis{SkladisteID: r.sk.ID, Dan: danas, Stavke: []models.PopisnaStavka{{VrstaID: "lopata", Potrebno: 5}}}
	moraProci(t, r.s.SpremiPopis(r.ctx, r.u, r.prava, p))
	if err := r.s.ZakljuciPopis(r.ctx, r.u, r.prava, p.ID); err == nil {
		t.Error("inventura bez ijedne prebrojane količine je zaključena")
	}
	r.moraStajati(t, "odbijeno", r.sk, "lopata", map[string]float64{models.OblikOsnovni: 7})
}

// Nasumičan promet, uz izmjene kataloga i nacrt spremljen prije ili poslije
// njega: prazna inventura nikad ne smanji količinu koje na dan inventure ili
// danas ima više od nule, a kad se zaključi, ni na taj dan ni danas ničega nema.
// Zaključuje se točno onda kad na dan inventure nečega ima manje od nule, ničega
// više, i kad se stanje do danas nije promijenilo.
func TestMtsPraznaInventuraNasumicno(t *testing.T) {
	r := novoRacunalo(t, "ured")
	danas := pocetakDana(time.Now().In(models.Zagreb))
	vrste := append(vrsteZaPodjelu(t, r, praznoINapunjeno()), "lopata")
	zakljuceno, odbijeno := 0, 0
	for sjeme := range uint64(400) {
		slucaj := rand.New(rand.NewPCG(sjeme, 297))
		sk := &models.Skladiste{Sektor: "B", AreaID: 34, Naziv: fmt.Sprintf("Skladište %d", sjeme), Aktivno: true}
		moraProci(t, r.s.SpremiSkladiste(r.ctx, r.prava, sk))
		dan := danas.AddDate(0, 0, -slucaj.IntN(4))
		nacrt := &models.Popis{SkladisteID: sk.ID, Dan: dan}
		for _, id := range vrste {
			nacrt.Stavke = append(nacrt.Stavke, models.PopisnaStavka{VrstaID: id}, models.PopisnaStavka{VrstaID: id, Oblik: models.OblikPunjeno})
		}
		moraProci(t, r.s.SpremiPopis(r.ctx, r.u, r.prava, nacrt))
		for range slucaj.IntN(6) {
			nasumicanPotez(t, r, slucaj, sk, vrste, danas)
		}
		prije := [2]map[string]float64{r.knjiga(t, sk, &dan), r.knjiga(t, sk, nil)}
		err := r.s.ZakljuciPopis(r.ctx, r.u, r.prava, nacrt.ID)
		poslije := [2]map[string]float64{r.knjiga(t, sk, &dan), r.knjiga(t, sk, nil)}
		if err != nil {
			odbijeno++
		} else {
			zakljuceno++
		}
		for i, stanje := range prije {
			for kljuc, k := range stanje {
				if k > 0 && poslije[i][kljuc] < k {
					t.Errorf("sjeme %d: %s smanjeno s %v na %v", sjeme, kljuc, k, poslije[i][kljuc])
				}
			}
		}
		if smije := smijePrazna(prije); smije != (err == nil) {
			t.Errorf("sjeme %d: na dan inventure %v, danas %v: %v", sjeme, prije[0], prije[1], err)
		}
		if err != nil && !reflect.DeepEqual(prije, poslije) {
			t.Errorf("sjeme %d: odbijena inventura je promijenila stanje %v u %v", sjeme, prije, poslije)
		}
		if err == nil && len(poslije[0])+len(poslije[1]) != 0 {
			t.Errorf("sjeme %d: poslije zaključenja na dan inventure ostaje %v, a danas %v", sjeme, poslije[0], poslije[1])
		}
	}
	if zakljuceno < 40 || odbijeno < 40 {
		t.Errorf("zaključeno %d, odbijeno %d: slijed ne provjerava oboje", zakljuceno, odbijeno)
	}
}

// nasumicanPotez upisuje jedan redak prometa kakav može doći razmjenom, bez
// provjere zalihe, ili mijenja vodi li se vrsta prazno i napunjeno
func nasumicanPotez(t *testing.T, r *racunalo, slucaj *rand.Rand, sk *models.Skladiste, vrste []string, danas time.Time) {
	t.Helper()
	id := vrste[slucaj.IntN(len(vrste))]
	if slucaj.IntN(5) == 0 {
		v, err := r.s.Vrsta(r.ctx, id)
		moraProci(t, err)
		if v.Oblici != nil {
			v.Oblici = nil
		} else {
			v.Oblici = praznoINapunjeno()
		}
		moraProci(t, r.s.repo.SaveVrsta(r.ctx, v))
		return
	}
	oblici := []string{models.OblikOsnovni, models.OblikPrazno, models.OblikPunjeno, models.OblikNeispravno}
	moraProci(t, r.s.repo.SavePromet(r.ctx, []models.Promet{{Datum: danas.AddDate(0, 0, -slucaj.IntN(6)), VrstaID: id, Oblik: oblici[slucaj.IntN(len(oblici))],
		Kolicina: float64(10 * (slucaj.IntN(6) - 3)), Vrsta: models.PrometOtpis, Sektor: "B", SkladisteID: sk.ID}}))
}

// knjiga zbraja zapisani promet skladišta po vrsti i obliku, bez nula, do
// zadanog dana; ne oslanja se na stanje koje čita program
func (r *racunalo) knjiga(t *testing.T, sk *models.Skladiste, naDan *time.Time) map[string]float64 {
	t.Helper()
	promet, err := r.s.repo.ListPromet(r.ctx, repository.FiltarPrometa{SkladisteID: sk.ID})
	moraProci(t, err)
	vrste, err := r.s.vrstePoOznaci(r.ctx)
	moraProci(t, err)
	out := map[string]float64{}
	for _, p := range promet {
		if naDan == nil || !pocetakDana(p.Datum).After(*naDan) {
			out[p.VrstaID+"|"+vrste[p.VrstaID].VodiKao(p.Oblik)] += p.Kolicina
		}
	}
	maps.DeleteFunc(out, func(_ string, k float64) bool { return k == 0 })
	return out
}

// smijePrazna je pravilo o praznoj inventuri, zapisano neovisno o programu
func smijePrazna(stanja [2]map[string]float64) bool {
	for _, k := range stanja[0] {
		if k > 0 {
			return false
		}
	}
	return len(stanja[0]) > 0 && maps.Equal(stanja[0], stanja[1])
}
