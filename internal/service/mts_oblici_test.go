package service

import (
	"context"
	"database/sql"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
)

// racunalo je jedno računalo sa sredstvima: skladište Osijek, vlastiti
// katalog i knjiga
type racunalo struct {
	ime   string
	s     *MtsService
	sk    *models.Skladiste
	ctx   context.Context
	u     *models.User
	prava *models.UserPermissions
	baza  *sql.DB
	rec   *ledger.Recorder
}

func novoRacunalo(t *testing.T, ime string) *racunalo {
	t.Helper()
	s, sk, ctx, u, prava, baza := pripremiMtsKao(t, ime)
	return &racunalo{ime: ime, s: s, sk: sk, ctx: ctx, u: u, prava: prava, baza: baza, rec: ledger.New(baza, ime)}
}

func moraProci(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// posaljiSve prenosi knjigu računala a na računalo b
func posaljiSve(t *testing.T, a, b *racunalo) {
	t.Helper()
	verzije, err := a.rec.Since(a.ctx, "", 0)
	moraProci(t, err)
	_, err = b.rec.Apply(b.ctx, verzije)
	moraProci(t, err)
	moraProci(t, repository.ApplyVersions(b.ctx, b.baza, b.rec, verzije))
}

// zahvat provodi zahvat u skladištu sk
func (r *racunalo) zahvat(t *testing.T, sk *models.Skladiste, z Zahvat) {
	t.Helper()
	z.SkladisteID = sk.ID
	if _, err := r.s.Provedi(r.ctx, r.u, r.prava, z); err != nil {
		t.Fatalf("%s: %s %v %s: %v", r.ime, z.Vrsta, z.Kolicina, z.Oblik, err)
	}
}

// podjela uključuje ili isključuje da se vrsta vodi prazno i napunjeno
func (r *racunalo) podjela(t *testing.T, vrstaID string, ukljuci bool) error {
	t.Helper()
	v, err := r.s.Vrsta(r.ctx, vrstaID)
	if err != nil || v == nil {
		t.Fatalf("vrsta %s: %v", vrstaID, err)
	}
	v.Oblici = nil
	if ukljuci {
		v.Oblici = praznoINapunjeno()
	}
	return r.s.SpremiVrstu(r.ctx, v)
}

func praznoINapunjeno() []string { return []string{models.OblikPrazno, models.OblikPunjeno} }

// poOblicima je stanje vrste u skladištu po oblicima, bez nula
func (r *racunalo) poOblicima(t *testing.T, sk *models.Skladiste, vrstaID string) map[string]float64 {
	t.Helper()
	stanje, err := r.s.StanjeSkladista(r.ctx, sk.ID, nil)
	moraProci(t, err)
	out := map[string]float64{}
	for _, sv := range stanje {
		for o, k := range sv.PoOblicima {
			if sv.Vrsta.ID == vrstaID && k != 0 {
				out[o] = k
			}
		}
	}
	return out
}

// moraStajati provjerava stanje vrste u skladištu po oblicima
func (r *racunalo) moraStajati(t *testing.T, kad string, sk *models.Skladiste, vrstaID string, ocekivano map[string]float64) {
	t.Helper()
	if ima := r.poOblicima(t, sk, vrstaID); !reflect.DeepEqual(ima, ocekivano) {
		t.Errorf("%s, %s: stanje %v, očekivano %v", r.ime, kad, ima, ocekivano)
	}
}

// inventura otvara inventuru skladišta na dan i upisuje prebrojano vrste
func (r *racunalo) inventura(t *testing.T, sk *models.Skladiste, vrstaID string, dan time.Time, prebrojano map[string]float64) *models.Popis {
	t.Helper()
	p, err := r.s.PredlozakPopisa(r.ctx, sk.ID, dan)
	moraProci(t, err)
	for oblik, k := range prebrojano {
		postaviPrebrojano(t, p, vrstaID, oblik, k)
	}
	moraProci(t, r.s.SpremiPopis(r.ctx, r.u, r.prava, p))
	return p
}

// prebrojanoVrste su stavke jedne vrste na popisu: oblik → prebrojano
func prebrojanoVrste(p *models.Popis, vrstaID string) map[string]float64 {
	out := map[string]float64{}
	for _, st := range p.Stavke {
		if st.VrstaID == vrstaID {
			out[st.Oblik] = st.Utvrdjeno
		}
	}
	return out
}

// vrsteZaPodjelu su vrsta iz propisanog popisa i vrsta koju je dodala
// organizacija; za obje vrijedi isto
func vrsteZaPodjelu(t *testing.T, r *racunalo, oblici []string) []string {
	t.Helper()
	vlastita := &models.VrstaSredstva{Grupa: models.GrupaMaterijal, Naziv: "Probne vreće", Jedinica: "kom", Aktivna: true, Oblici: oblici}
	moraProci(t, r.s.SpremiVrstu(r.ctx, vlastita))
	izPopisa, err := r.s.Vrsta(r.ctx, "jumbo-vrece")
	moraProci(t, err)
	izPopisa.Oblici = oblici
	moraProci(t, r.s.SpremiVrstu(r.ctx, izPopisa))
	return []string{izPopisa.ID, vlastita.ID}
}

// krajPoruke je završetak poruke o isključivanju, isti u svakom slučaju
const krajPoruke = "Kad vrste više nigdje nema, isključi „Vodi se prazno i napunjeno” i istu količinu ispravne robe upiši kao novu primku. Neispravnu robu ne upisuj u nju."

// Vrsta koja se vodi prazno i napunjeno ne može se početi voditi zajedno dok
// je ima u skladištu, na terenu ili na putu. Poruka kaže gdje je i što
// napraviti; kad se sve raščisti, izmjena prolazi i ostaje poslije pokretanja,
// a knjiga prometa i dalje pokazuje oblike kako su zapisani.
func TestMtsPodjelaSeNeIskljucujeDokRobeIma(t *testing.T) {
	r := novoRacunalo(t, "ured")
	naTeren := func(vrsta, vrstaID, oblik string, k float64) Zahvat {
		return Zahvat{Vrsta: vrsta, VrstaID: vrstaID, Oblik: oblik, Kolicina: k, AreaID: 34, SectionCode: "B.34.1"}
	}
	for _, id := range vrsteZaPodjelu(t, r, praznoINapunjeno()) {
		t.Run(id, func(t *testing.T) {
			r.zahvat(t, r.sk, Zahvat{Vrsta: models.PrometPrimka, VrstaID: id, Oblik: models.OblikPrazno, Kolicina: 1200})
			r.zahvat(t, r.sk, Zahvat{Vrsta: models.PrometPunjenje, VrstaID: id, Kolicina: 80})
			r.zahvat(t, r.sk, naTeren(models.PrometIzdano, id, models.OblikPunjeno, 50))
			zaprimiSve(t, r.s, r.ctx, r.u)
			r.zahvat(t, r.sk, naTeren(models.PrometIzdano, id, models.OblikPunjeno, 30))

			v, err := r.s.Vrsta(r.ctx, id)
			moraProci(t, err)
			ocekivano := "Izmjena nije spremljena. Vrsta „" + v.Naziv + "” mora se i dalje voditi prazno i napunjeno jer je još ima: " +
				"prazno u skladištu „Centralno skladište Osijek” 1\u00a0120 " + v.Jedinica + "; napunjeno na terenu 50 " + v.Jedinica + " i na putu 30 " + v.Jedinica + ". " +
				"Prvo zaprimi što je na putu prema terenu i sve s terena vrati u skladište, zatim zaprimi sve što je na putu, pa otpiši što je u skladištima. " +
				krajPoruke
			if err := r.podjela(t, id, false); err == nil || err.Error() != ocekivano {
				t.Errorf("poruka:\n%v\nočekivano:\n%s", err, ocekivano)
			}
			mora := func(gdje string) {
				t.Helper()
				if err := r.podjela(t, id, false); err == nil || !strings.Contains(err.Error(), "jer je još ima: "+gdje+". Prvo") {
					t.Errorf("poruka %v ne kaže samo %q", err, gdje)
				}
				if v, err := r.s.Vrsta(r.ctx, id); err != nil || !v.ImaOblike() {
					t.Fatalf("podjela je ipak isključena: %+v, %v", v, err)
				}
			}
			r.zahvat(t, r.sk, Zahvat{Vrsta: models.PrometOtpis, VrstaID: id, Oblik: models.OblikPrazno, Kolicina: 1120})
			r.zahvat(t, r.sk, naTeren(models.PrometUtrosak, id, models.OblikPunjeno, 50))
			mora("napunjeno na putu 30 " + v.Jedinica)
			zaprimiSve(t, r.s, r.ctx, r.u)
			mora("napunjeno na terenu 30 " + v.Jedinica)
			r.zahvat(t, r.sk, naTeren(models.PrometUtrosak, id, models.OblikPunjeno, 30))
			r.zahvat(t, r.sk, Zahvat{Vrsta: models.PrometPrimka, VrstaID: id, Oblik: models.OblikNeispravno, Kolicina: 4})
			mora("neispravno u skladištu „Centralno skladište Osijek” 4 " + v.Jedinica)
			r.zahvat(t, r.sk, Zahvat{Vrsta: models.PrometOtpis, VrstaID: id, Oblik: models.OblikNeispravno, Kolicina: 4})

			knjiga, err := r.s.Promet(r.ctx, repository.FiltarPrometa{VrstaID: id})
			moraProci(t, err)
			moraProci(t, r.podjela(t, id, false))
			moraProci(t, r.s.repo.OsigurajKatalog(r.ctx))
			if v, err := r.s.Vrsta(r.ctx, id); err != nil || v.ImaOblike() {
				t.Errorf("isključena podjela se vratila: %+v, %v", v, err)
			}
			if ima, err := r.s.Promet(r.ctx, repository.FiltarPrometa{VrstaID: id}); err != nil || !reflect.DeepEqual(ima, knjiga) {
				t.Errorf("knjiga prometa poslije isključivanja:\n%+v\nprije:\n%+v, %v", ima, knjiga, err)
			}
			r.zahvat(t, r.sk, Zahvat{Vrsta: models.PrometPrimka, VrstaID: id, Kolicina: 7})
			r.moraStajati(t, "poslije isključivanja", r.sk, id, map[string]float64{models.OblikOsnovni: 7})
		})
	}
}

// Koraci iz poruke o isključivanju rade kad se provedu redom kojim pišu: vrsta
// se poslije njih doista da isključiti, a u novoj primci je samo ispravna roba.
func TestMtsKoraciPorukeVodeDoIskljucivanja(t *testing.T) {
	danas := pocetakDana(time.Now().In(models.Zagreb))
	const uObaSkladista = "prazno u skladištu „Centralno skladište Osijek” "
	for _, sl := range []struct {
		ime          string
		premaTerenu  float64 // na putu prema terenu
		minus        bool    // u drugom skladištu manje od nule
		gdje, koraci string
	}{
		{"teren, put i skladišta", 0, false,
			uObaSkladista + "45 kom, na terenu 40 kom i na putu 15 kom; neispravno u skladištu „Centralno skladište Osijek” 10 kom",
			"Prvo vrati u skladište što je na terenu, zatim zaprimi sve što je na putu, pa otpiši što je u skladištima. "},
		{"i na putu prema terenu, uz minus", 5, true,
			uObaSkladista + "40 kom, u skladištu „Skladište Ribnjak” -20 kom, na terenu 40 kom i na putu 20 kom; napunjeno u skladištu „Skladište Ribnjak” 20 kom; " +
				"neispravno u skladištu „Centralno skladište Osijek” 10 kom",
			"Prvo zaprimi što je na putu prema terenu i sve s terena vrati u skladište, zatim zaprimi sve što je na putu, pa otpiši što je u skladištima. " +
				"Količinu manju od nule ne otpisuj, nego je na kraju riješi inventurom tog skladišta na današnji dan. "},
	} {
		t.Run(sl.ime, func(t *testing.T) {
			r := novoRacunalo(t, "ured")
			id, drugo := vrsteZaPodjelu(t, r, praznoINapunjeno())[1], drugoSkladiste(t, r)
			teren := func(vrsta string, k float64) Zahvat {
				return Zahvat{Vrsta: vrsta, VrstaID: id, Oblik: models.OblikPrazno, Kolicina: k, AreaID: 34, SectionCode: "B.34.1"}
			}
			zaprimi := func(samoTeren bool) {
				t.Helper()
				posiljke, err := r.s.NaPutu(r.ctx, repository.FiltarPosiljki{})
				moraProci(t, err)
				for _, p := range posiljke {
					if samoTeren && p.Slanje.PremaSkladisteID != "" {
						continue
					}
					_, err := r.s.Zaprimi(r.ctx, r.u, glavniAdmin, Zaprimanje{VezaID: p.Slanje.VezaID, Kolicina: p.NaPutu()})
					moraProci(t, err)
				}
			}
			odbijeno := func(kad string) {
				t.Helper()
				if err := r.podjela(t, id, false); err == nil {
					t.Fatalf("%s: podjela je isključena prije zadnjeg koraka", kad)
				}
			}
			r.zahvat(t, r.sk, Zahvat{Vrsta: models.PrometPrimka, VrstaID: id, Oblik: models.OblikPrazno, Kolicina: 100})
			r.zahvat(t, r.sk, Zahvat{Vrsta: models.PrometPrimka, VrstaID: id, Oblik: models.OblikNeispravno, Kolicina: 10})
			r.zahvat(t, r.sk, teren(models.PrometIzdano, 40))
			zaprimi(true)
			r.zahvat(t, r.sk, Zahvat{Vrsta: models.PrometPrijenos, VrstaID: id, Oblik: models.OblikPrazno, Kolicina: 15, NaSkladisteID: drugo.ID})
			if sl.premaTerenu > 0 {
				r.zahvat(t, r.sk, teren(models.PrometIzdano, sl.premaTerenu))
			}
			if sl.minus { // kakav ostane kad se podjela isključi i opet uključi
				redak := models.Promet{Datum: danas, VrstaID: id, Vrsta: models.PrometPunjenje, Sektor: "B", SkladisteID: drugo.ID}
				prazno, napunjeno := redak, redak
				prazno.Oblik, prazno.Kolicina = models.OblikPrazno, -20
				napunjeno.Oblik, napunjeno.Kolicina = models.OblikPunjeno, 20
				moraProci(t, r.s.repo.SavePromet(r.ctx, []models.Promet{prazno, napunjeno}))
			}
			// druga vrsta na putu prema terenu ne mijenja poruku
			r.zahvat(t, r.sk, Zahvat{Vrsta: models.PrometPrimka, VrstaID: "lopata", Kolicina: 3})
			r.zahvat(t, r.sk, Zahvat{Vrsta: models.PrometIzdano, VrstaID: "lopata", Kolicina: 3, AreaID: 34, SectionCode: "B.34.1"})
			ocekivano := "Izmjena nije spremljena. Vrsta „Probne vreće” mora se i dalje voditi prazno i napunjeno jer je još ima: " + sl.gdje + ". " + sl.koraci + krajPoruke
			if err := r.podjela(t, id, false); err == nil || err.Error() != ocekivano {
				t.Fatalf("poruka:\n%v\nočekivano:\n%s", err, ocekivano)
			}

			if sl.premaTerenu > 0 {
				zaprimi(true)
				odbijeno("zaprimljeno na terenu")
			}
			r.zahvat(t, r.sk, teren(models.PrometPovrat, 40+sl.premaTerenu))
			odbijeno("vraćeno s terena")
			zaprimi(false)
			odbijeno("sve zaprimljeno")
			for _, sk := range []*models.Skladiste{r.sk, drugo} {
				for oblik, k := range r.poOblicima(t, sk, id) {
					if k > 0 {
						r.zahvat(t, sk, Zahvat{Vrsta: models.PrometOtpis, VrstaID: id, Oblik: oblik, Kolicina: k})
					}
				}
			}
			if sl.minus {
				odbijeno("minus prije inventure")
				p := r.inventura(t, drugo, id, danas, map[string]float64{models.OblikPrazno: 0, models.OblikPunjeno: 0})
				moraProci(t, r.s.ZakljuciPopis(r.ctx, r.u, r.prava, p.ID))
			}
			moraProci(t, r.podjela(t, id, false))
			r.zahvat(t, r.sk, Zahvat{Vrsta: models.PrometPrimka, VrstaID: id, Kolicina: 100})
			r.moraStajati(t, "poslije nove primke", r.sk, id, map[string]float64{models.OblikOsnovni: 100})
			r.moraStajati(t, "poslije nove primke", drugo, id, map[string]float64{})
		})
	}
}

// Podjela isključena pa opet uključena može otkriti da je praznih otpisano
// više nego što ih je bilo. Uključivanje prolazi, a upozorenje kaže u kojem je
// skladištu minus. Inventura ga riješi, i tada upozorenja više nema.
func TestMtsUpozorenjeManjeOdNule(t *testing.T) {
	r := novoRacunalo(t, "ured")
	id, drugo := vrsteZaPodjelu(t, r, praznoINapunjeno())[1], drugoSkladiste(t, r)
	upozorenje := func(ocekivano string) {
		t.Helper()
		v, err := r.s.Vrsta(r.ctx, id)
		moraProci(t, err)
		if ima, err := r.s.UpozorenjeManjeOdNule(r.ctx, v); err != nil || ima != ocekivano {
			t.Errorf("upozorenje %q, %v; očekivano %q", ima, err, ocekivano)
		}
	}
	for _, sk := range []*models.Skladiste{r.sk, drugo} {
		r.zahvat(t, sk, Zahvat{Vrsta: models.PrometPrimka, VrstaID: id, Oblik: models.OblikPrazno, Kolicina: 50})
		r.zahvat(t, sk, Zahvat{Vrsta: models.PrometPunjenje, VrstaID: id, Kolicina: 20})
	}
	upozorenje("")
	v, err := r.s.Vrsta(r.ctx, id)
	moraProci(t, err)
	v.Oblici = nil
	moraProci(t, r.s.repo.SaveVrsta(r.ctx, v)) // bez provjere, kao izmjena s drugog računala
	r.zahvat(t, r.sk, Zahvat{Vrsta: models.PrometOtpis, VrstaID: id, Kolicina: 50})
	r.zahvat(t, drugo, Zahvat{Vrsta: models.PrometOtpis, VrstaID: id, Kolicina: 31.5})
	upozorenje("")

	moraProci(t, r.podjela(t, id, true))
	r.moraStajati(t, "opet uključeno", r.sk, id, map[string]float64{models.OblikPrazno: -20, models.OblikPunjeno: 20})
	upozorenje("Stanje je po knjizi manje od nule: u skladištu „Centralno skladište Osijek” prazno -20 kom; u skladištu „Skladište Ribnjak” prazno -1,5 kom. " +
		"Riješi to inventurom: upiši koliko je u skladištu stvarno prebrojano i zaključi je. " +
		"Ako u skladištu nema ničega, a po knjizi robe još ima, prvo je otpiši.")

	// prvo skladište je prazno, pa se 20 napunjenih prvo otpiše
	r.zahvat(t, r.sk, Zahvat{Vrsta: models.PrometOtpis, VrstaID: id, Oblik: models.OblikPunjeno, Kolicina: 20})
	for sk, prebrojano := range map[*models.Skladiste]float64{r.sk: 0, drugo: 18.5} {
		p := r.inventura(t, sk, id, pocetakDana(time.Now().In(models.Zagreb)), map[string]float64{models.OblikPrazno: 0, models.OblikPunjeno: prebrojano})
		moraProci(t, r.s.ZakljuciPopis(r.ctx, r.u, r.prava, p.ID))
	}
	upozorenje("")
	r.moraStajati(t, "poslije inventure", r.sk, id, map[string]float64{})
	r.moraStajati(t, "poslije inventure", drugo, id, map[string]float64{models.OblikPunjeno: 18.5})

	_, err = r.baza.Exec(`ALTER TABLE mts_promet RENAME TO mts_promet_drugo`)
	moraProci(t, err)
	if v, err = r.s.Vrsta(r.ctx, id); err != nil {
		t.Fatal(err)
	}
	if ima, err := r.s.UpozorenjeManjeOdNule(r.ctx, v); err == nil {
		t.Errorf("stanje se nije dalo pročitati, a upozorenje je %q", ima)
	}
}

// Vrsta bez ikakvog prometa mijenja se slobodno, i ostaje tako poslije
// ponovnog pokretanja programa
func TestMtsPodjelaVrsteBezPrometaSeIskljucuje(t *testing.T) {
	r := novoRacunalo(t, "ured")
	for _, id := range vrsteZaPodjelu(t, r, praznoINapunjeno()) {
		moraProci(t, r.podjela(t, id, false))
		moraProci(t, r.s.repo.OsigurajKatalog(r.ctx))
		if v, err := r.s.Vrsta(r.ctx, id); err != nil || v.ImaOblike() {
			t.Errorf("%s: isključena podjela se vratila: %+v, %v", id, v, err)
		}
	}
}

// Kad se podjela uključi, sve što je dotad bilo upisano pokazuje se kao
// prazno: u skladištu, na terenu, na putu i u knjizi prometa. Zapisi se ne
// mijenjaju, ni promet ni zaključena inventura. Roba se dalje izdaje, zaprima
// i vraća, a inventura je broji jednom.
func TestMtsUkljucenaPodjelaCitaPrometKaoPrazno(t *testing.T) {
	r := novoRacunalo(t, "ured")
	naTeren := func(vrsta, vrstaID, oblik string, k float64) Zahvat {
		return Zahvat{Vrsta: vrsta, VrstaID: vrstaID, Oblik: oblik, Kolicina: k, AreaID: 34, SectionCode: "B.34.1"}
	}
	danas := pocetakDana(time.Now().In(models.Zagreb))
	for i, id := range vrsteZaPodjelu(t, r, nil) {
		t.Run(id, func(t *testing.T) {
			prijeInventure := danas.AddDate(0, 0, -20+i)
			r.zahvat(t, r.sk, Zahvat{Vrsta: models.PrometPrimka, VrstaID: id, Kolicina: 95, Datum: prijeInventure})
			zakljucena := r.inventura(t, r.sk, id, prijeInventure, map[string]float64{models.OblikOsnovni: 100})
			moraProci(t, r.s.ZakljuciPopis(r.ctx, r.u, r.prava, zakljucena.ID))
			prije, err := r.s.Popis(r.ctx, zakljucena.ID)
			moraProci(t, err)
			r.zahvat(t, r.sk, naTeren(models.PrometIzdano, id, "", 20))
			zaprimiSve(t, r.s, r.ctx, r.u)
			r.zahvat(t, r.sk, naTeren(models.PrometIzdano, id, "", 10))
			zapisano, err := r.s.repo.ListPromet(r.ctx, repository.FiltarPrometa{VrstaID: id})
			moraProci(t, err)

			moraProci(t, r.podjela(t, id, true))

			r.moraStajati(t, "uključeno", r.sk, id, map[string]float64{models.OblikPrazno: 70})
			promet, err := r.s.Promet(r.ctx, repository.FiltarPrometa{VrstaID: id})
			moraProci(t, err)
			if len(promet) != 5 {
				t.Errorf("redaka prometa: %d, očekivano 5", len(promet))
			}
			for _, p := range promet {
				if p.Oblik != models.OblikPrazno {
					t.Errorf("promet %s %v u knjizi ima oblik %q", p.Vrsta, p.Kolicina, p.Oblik)
				}
			}
			if ostalo, err := r.s.repo.ListPromet(r.ctx, repository.FiltarPrometa{VrstaID: id}); err != nil || !reflect.DeepEqual(ostalo, zapisano) {
				t.Errorf("zapisani promet je promijenjen:\n%+v\n%+v, %v", zapisano, ostalo, err)
			}
			poslije, err := r.s.Popis(r.ctx, zakljucena.ID)
			moraProci(t, err)
			if !reflect.DeepEqual(prije, poslije) {
				t.Errorf("zaključena inventura je promijenjena:\n%+v\n%+v", prije, poslije)
			}
			// na putu 10, na terenu 20: zaprimi se i vrati kao prazno
			zaprimiSve(t, r.s, r.ctx, r.u)
			r.zahvat(t, r.sk, naTeren(models.PrometPovrat, id, models.OblikPrazno, 30))
			zaprimiSve(t, r.s, r.ctx, r.u)
			r.moraStajati(t, "vraćeno", r.sk, id, map[string]float64{models.OblikPrazno: 100})

			p := r.inventura(t, r.sk, id, danas.AddDate(0, 0, -i), map[string]float64{models.OblikPrazno: 60, models.OblikPunjeno: 40})
			moraProci(t, r.s.ZakljuciPopis(r.ctx, r.u, r.prava, p.ID))
			r.moraStajati(t, "poslije inventure", r.sk, id, map[string]float64{models.OblikPrazno: 60, models.OblikPunjeno: 40})

			// obrazac otvoren prije izmjene šalje zahvat bez oblika: sada se odbija
			// s porukom da se odabere oblik, a s odabranim oblikom prolazi
			if _, err := r.s.Provedi(r.ctx, r.u, r.prava, Zahvat{Vrsta: models.PrometOtpis, SkladisteID: r.sk.ID, VrstaID: id, Kolicina: 60}); err == nil || !strings.Contains(err.Error(), "odaberi oblik") {
				t.Errorf("otpis bez oblika za sredstvo s oblicima: %v", err)
			}
			r.zahvat(t, r.sk, Zahvat{Vrsta: models.PrometOtpis, VrstaID: id, Oblik: models.OblikPrazno, Kolicina: 60})
			r.moraStajati(t, "otpis praznog", r.sk, id, map[string]float64{models.OblikPunjeno: 40})
		})
	}
}

// Inventura koja je u izradi dok se katalog mijenja zadržava prebrojano, a
// zaključenje je ne knjiži još jednom. Isto vrijedi za otključanu inventuru.
func TestMtsInventuraUIzradiPrezivljavaPromjenuPodjele(t *testing.T) {
	danas := pocetakDana(time.Now().In(models.Zagreb))
	slucajevi := []struct {
		ime              string
		prije            []string
		primka           string
		prebrojano       map[string]float64
		poslije          []string
		uNacrtu, uStanju map[string]float64
	}{
		{"uključi", nil, models.OblikOsnovni, map[string]float64{models.OblikOsnovni: 90}, praznoINapunjeno(),
			map[string]float64{models.OblikPrazno: 90, models.OblikPunjeno: 0}, map[string]float64{models.OblikPrazno: 90}},
		{"isključi", praznoINapunjeno(), models.OblikPrazno, map[string]float64{models.OblikPrazno: 60, models.OblikPunjeno: 30}, nil,
			map[string]float64{models.OblikOsnovni: 90}, map[string]float64{models.OblikOsnovni: 90}},
	}
	for _, sl := range slucajevi {
		for _, otkljucana := range []bool{false, true} {
			t.Run(sl.ime+map[bool]string{false: " nacrt", true: " otključana"}[otkljucana], func(t *testing.T) {
				r := novoRacunalo(t, "ured")
				id := vrsteZaPodjelu(t, r, sl.prije)[1]
				r.zahvat(t, r.sk, Zahvat{Vrsta: models.PrometPrimka, VrstaID: id, Oblik: sl.primka, Kolicina: 100, Datum: danas.AddDate(0, 0, -3)})
				p := r.inventura(t, r.sk, id, danas, sl.prebrojano)
				if otkljucana {
					moraProci(t, r.s.ZakljuciPopis(r.ctx, r.u, r.prava, p.ID))
				}
				v, err := r.s.Vrsta(r.ctx, id)
				moraProci(t, err)
				v.Oblici = sl.poslije
				moraProci(t, r.s.repo.SaveVrsta(r.ctx, v)) // bez provjere, kao izmjena s drugog računala
				if otkljucana {
					moraProci(t, r.s.OtkljucajPopis(r.ctx, r.u, glavniAdmin, p.ID))
				}

				nacrt, err := r.s.Popis(r.ctx, p.ID)
				moraProci(t, err)
				if ima := prebrojanoVrste(nacrt, id); !reflect.DeepEqual(ima, sl.uNacrtu) {
					t.Errorf("nacrt: %v, očekivano %v", ima, sl.uNacrtu)
				}
				var knjizno float64
				for _, st := range nacrt.Stavke {
					if st.VrstaID == id {
						knjizno += st.Knjizno
					}
				}
				if knjizno != 100 {
					t.Errorf("knjižno u nacrtu: %v, očekivano 100", knjizno)
				}
				moraProci(t, r.s.ZakljuciPopis(r.ctx, r.u, r.prava, p.ID))
				r.moraStajati(t, "poslije zaključenja", r.sk, id, sl.uStanju)
			})
		}
	}
}

// Dva računala mijenjaju istu vrstu ili njezin promet prije razmjene. Poslije
// razmjene oba pokazuju isto, sva se roba da izdati, a inventura je ne
// udvostruči.
func TestMtsDvaRacunalaMijenjajuPodjelu(t *testing.T) {
	primka := func(oblik string, k float64) Zahvat {
		return Zahvat{Vrsta: models.PrometPrimka, Oblik: oblik, Kolicina: k}
	}
	slucajevi := []struct {
		ime    string
		oblici []string
		zaliha float64
		naPutu float64
		radi   func(t *testing.T, a, b *racunalo, id string)
		stanje map[string]float64
	}{
		{"jedno uključi, drugo primi robu", nil, 100, 0, func(t *testing.T, a, b *racunalo, id string) {
			moraProci(t, a.podjela(t, id, true))
			z := primka(models.OblikOsnovni, 50)
			z.VrstaID = id
			b.zahvat(t, a.sk, z)
		}, map[string]float64{models.OblikPrazno: 150}},
		{"jedno uključi, drugo zaprimi s puta", nil, 100, 40, func(t *testing.T, a, b *racunalo, id string) {
			moraProci(t, a.podjela(t, id, true))
			zaprimiSve(t, b.s, b.ctx, b.u)
		}, map[string]float64{models.OblikPrazno: 60}},
		{"jedno isključi, drugo primi prazno i napuni", praznoINapunjeno(), 0, 0, func(t *testing.T, a, b *racunalo, id string) {
			moraProci(t, a.podjela(t, id, false))
			z := primka(models.OblikPrazno, 50)
			z.VrstaID = id
			b.zahvat(t, a.sk, z)
			b.zahvat(t, a.sk, Zahvat{Vrsta: models.PrometPunjenje, VrstaID: id, Kolicina: 20})
		}, map[string]float64{models.OblikOsnovni: 50}},
		{"jedno uključi, drugo poslije promijeni naziv", nil, 100, 0, func(t *testing.T, a, b *racunalo, id string) {
			moraProci(t, a.podjela(t, id, true))
			time.Sleep(2 * time.Millisecond) // druga izmjena je novija i vrijedi
			v, err := b.s.Vrsta(b.ctx, id)
			moraProci(t, err)
			v.Naziv = "Vreće za probu"
			moraProci(t, b.s.SpremiVrstu(b.ctx, v))
		}, map[string]float64{models.OblikOsnovni: 100}},
		{"oba uključe", nil, 100, 0, func(t *testing.T, a, b *racunalo, id string) {
			moraProci(t, a.podjela(t, id, true))
			moraProci(t, b.podjela(t, id, true))
		}, map[string]float64{models.OblikPrazno: 100}},
	}
	danas := pocetakDana(time.Now().In(models.Zagreb))
	for _, sl := range slucajevi {
		t.Run(sl.ime, func(t *testing.T) {
			a, b := novoRacunalo(t, "ured"), novoRacunalo(t, "teren")
			id := vrsteZaPodjelu(t, a, sl.oblici)[1]
			if sl.zaliha > 0 {
				z := primka(models.OblikOsnovni, sl.zaliha)
				z.VrstaID = id
				a.zahvat(t, a.sk, z)
			}
			if sl.naPutu > 0 {
				a.zahvat(t, a.sk, Zahvat{Vrsta: models.PrometPrijenos, VrstaID: id, Kolicina: sl.naPutu, NaSkladisteID: drugoSkladiste(t, a).ID})
			}
			posaljiSve(t, a, b)
			sl.radi(t, a, b, id)
			posaljiSve(t, a, b)
			posaljiSve(t, b, a)

			for _, r := range []*racunalo{a, b} {
				r.moraStajati(t, "poslije razmjene", a.sk, id, sl.stanje)
			}
			ukupno := 0.0
			for _, k := range sl.stanje {
				ukupno += k
			}
			p := a.inventura(t, a.sk, id, danas, sl.stanje)
			moraProci(t, a.s.ZakljuciPopis(a.ctx, a.u, a.prava, p.ID))
			a.moraStajati(t, "poslije inventure", a.sk, id, sl.stanje)
			for oblik := range sl.stanje {
				b.zahvat(t, a.sk, Zahvat{Vrsta: models.PrometOtpis, VrstaID: id, Oblik: oblik, Kolicina: ukupno})
			}
			b.moraStajati(t, "sve otpisano", a.sk, id, map[string]float64{})
		})
	}
}

// Jedno računalo otključa inventuru i zaključi je ponovno, a drugo prije
// razmjene mijenja vrstu u katalogu. Izmjena vrste ne smije vratiti usklađenje
// koje je otključavanje obrisalo: poslije razmjene oba pokazuju prebrojano.
func TestMtsIzmjenaVrsteNeVracaObrisanoUskladjenje(t *testing.T) {
	danas := pocetakDana(time.Now().In(models.Zagreb))
	napomena := func(t *testing.T, r *racunalo, id string) {
		v, err := r.s.Vrsta(r.ctx, id)
		moraProci(t, err)
		v.Napomena = "nova napomena"
		moraProci(t, r.s.SpremiVrstu(r.ctx, v))
	}
	ukljuci := func(t *testing.T, r *racunalo, id string) { moraProci(t, r.podjela(t, id, true)) }
	for _, sl := range []struct {
		ime string
		// prije radi a dok b još ne zna, a kasnije pošto b ponovno zaključi
		prije, kasnije func(t *testing.T, r *racunalo, id string)
	}{
		{"uključi podjelu", nil, ukljuci},
		{"spremi samo napomenu", ukljuci, napomena},
	} {
		for _, ponovno := range []bool{true, false} {
			t.Run(sl.ime+map[bool]string{true: ", ponovno zaključena", false: ", samo otključana"}[ponovno], func(t *testing.T) {
				a, b := novoRacunalo(t, "ured"), novoRacunalo(t, "teren")
				razmjena := func() { posaljiSve(t, a, b); posaljiSve(t, b, a) }
				id := vrsteZaPodjelu(t, a, nil)[1]
				a.zahvat(t, a.sk, Zahvat{Vrsta: models.PrometPrimka, VrstaID: id, Kolicina: 100, Datum: danas.AddDate(0, 0, -5)})
				razmjena()
				if sl.prije != nil {
					sl.prije(t, a, id)
				}
				p := b.inventura(t, a.sk, id, danas.AddDate(0, 0, -1), map[string]float64{models.OblikOsnovni: 90})
				moraProci(t, b.s.ZakljuciPopis(b.ctx, b.u, b.prava, p.ID))
				razmjena()

				moraProci(t, b.s.OtkljucajPopis(b.ctx, b.u, glavniAdmin, p.ID))
				stanje := map[string]float64{models.OblikPrazno: 100}
				if ponovno {
					moraProci(t, b.s.ZakljuciPopis(b.ctx, b.u, b.prava, p.ID))
					stanje[models.OblikPrazno] = 90
				}
				time.Sleep(2 * time.Millisecond) // izmjena vrste je novija od brisanja
				sl.kasnije(t, a, id)
				razmjena()

				for _, r := range []*racunalo{a, b} {
					r.moraStajati(t, "poslije razmjene", a.sk, id, stanje)
				}
			})
		}
	}
}

// Pošiljka je poslana, a na drugom se računalu promijeni vodi li se vrsta prazno
// i napunjeno. Zaprimljeno i otpisan manjak upisuju se u obliku u kojem je roba
// poslana, a stanje na odredištu čita se po katalogu.
func TestMtsPosiljkaZadrzavaZapisanOblik(t *testing.T) {
	for _, sl := range []struct {
		ime           string
		prije, zatim  []string
		zapisano      string
		naOdredistu   map[string]float64
		opetPrijeKako map[string]float64
	}{
		{"poslano zajedno, sada odvojeno", nil, praznoINapunjeno(), models.OblikOsnovni,
			map[string]float64{models.OblikPrazno: 25}, map[string]float64{models.OblikOsnovni: 25}},
		{"poslano napunjeno, sada zajedno", praznoINapunjeno(), nil, models.OblikPunjeno,
			map[string]float64{models.OblikOsnovni: 25}, map[string]float64{models.OblikPunjeno: 25}},
	} {
		t.Run(sl.ime, func(t *testing.T) {
			r := novoRacunalo(t, "ured")
			id, drugo := vrsteZaPodjelu(t, r, sl.prije)[1], drugoSkladiste(t, r)
			katalog := func(oblici []string) { // bez provjere, kao izmjena s drugog računala
				v, err := r.s.Vrsta(r.ctx, id)
				moraProci(t, err)
				v.Oblici = oblici
				moraProci(t, r.s.repo.SaveVrsta(r.ctx, v))
			}
			r.zahvat(t, r.sk, Zahvat{Vrsta: models.PrometPrimka, VrstaID: id, Oblik: sl.zapisano, Kolicina: 40})
			r.zahvat(t, r.sk, Zahvat{Vrsta: models.PrometPrijenos, VrstaID: id, Oblik: sl.zapisano, Kolicina: 30, NaSkladisteID: drugo.ID})
			katalog(sl.zatim)
			posiljke, err := r.s.NaPutu(r.ctx, repository.FiltarPosiljki{})
			if err != nil || len(posiljke) != 1 {
				t.Fatalf("na putu: %+v, %v", posiljke, err)
			}
			if _, uStanju := sl.naOdredistu[posiljke[0].Slanje.Oblik]; !uStanju {
				t.Errorf("na putu se pokazuje kao %q, a ne kako se vrsta sada vodi", posiljke[0].Slanje.Oblik)
			}
			veza := posiljke[0].Slanje.VezaID
			_, err = r.s.Zaprimi(r.ctx, r.u, glavniAdmin, Zaprimanje{VezaID: veza, Kolicina: 25})
			moraProci(t, err)
			_, err = r.s.OtpisiManjak(r.ctx, r.u, glavniAdmin, veza, "poderane pri utovaru")
			moraProci(t, err)

			redci, err := r.s.PrometPotvrde(r.ctx, veza)
			moraProci(t, err)
			if len(redci) != 4 {
				t.Errorf("redaka pošiljke %d, očekivano slanje, zaprimanje i dva retka manjka", len(redci))
			}
			for _, p := range redci {
				if p.Oblik != sl.zapisano {
					t.Errorf("%s %v upisano je kao %q, a poslano kao %q", p.Vrsta, p.Kolicina, p.Oblik, sl.zapisano)
				}
			}
			r.moraStajati(t, "zaprimljeno", drugo, id, sl.naOdredistu)
			katalog(sl.prije)
			r.moraStajati(t, "katalog opet kao pri slanju", drugo, id, sl.opetPrijeKako)
		})
	}
}

// neispravnoUSkladistu su vreće od kojih je 100 praznih i 10 neispravnih
func neispravnoUSkladistu(t *testing.T, r *racunalo, dan time.Time) string {
	t.Helper()
	id := vrsteZaPodjelu(t, r, praznoINapunjeno())[1]
	r.zahvat(t, r.sk, Zahvat{Vrsta: models.PrometPrimka, VrstaID: id, Oblik: models.OblikPrazno, Kolicina: 100, Datum: dan})
	r.zahvat(t, r.sk, Zahvat{Vrsta: models.PrometPrimka, VrstaID: id, Oblik: models.OblikNeispravno, Kolicina: 10, Datum: dan})
	return id
}

// Inventura broji neispravnu robu u zasebnom retku kad je po knjizi ima, pa
// se ista roba ne upisuje i kao ispravna i kao neispravna
func TestMtsInventuraBrojiNeispravno(t *testing.T) {
	danas := pocetakDana(time.Now().In(models.Zagreb))
	r := novoRacunalo(t, "ured")
	id := neispravnoUSkladistu(t, r, danas.AddDate(0, 0, -10))

	p, err := r.s.PredlozakPopisa(r.ctx, r.sk.ID, danas.AddDate(0, 0, -2))
	moraProci(t, err)
	if ima := prebrojanoVrste(p, id); !reflect.DeepEqual(ima, map[string]float64{models.OblikPrazno: 100, models.OblikPunjeno: 0, models.OblikNeispravno: 10}) {
		t.Errorf("nova inventura nudi %v", ima)
	}
	if ima := prebrojanoVrste(p, "jumbo-vrece"); len(ima) != 2 {
		t.Errorf("vrsta bez neispravne robe: %v", ima)
	}
	p = r.inventura(t, r.sk, id, p.Dan, map[string]float64{models.OblikPrazno: 104, models.OblikNeispravno: 6})
	moraProci(t, r.s.ZakljuciPopis(r.ctx, r.u, r.prava, p.ID))
	r.moraStajati(t, "poslije inventure", r.sk, id, map[string]float64{models.OblikPrazno: 104, models.OblikNeispravno: 6})

	p = r.inventura(t, r.sk, id, danas, map[string]float64{models.OblikPrazno: 110, models.OblikNeispravno: 0})
	moraProci(t, r.s.ZakljuciPopis(r.ctx, r.u, r.prava, p.ID))
	r.moraStajati(t, "sve je popravljeno", r.sk, id, map[string]float64{models.OblikPrazno: 110})
}

// Nacrt stariji od neispravne robe dobiva redak za nju s knjižnom količinom.
// Zaključen bez izmjene ništa ne mijenja, a prazan se i dalje ne zaključuje.
func TestMtsNacrtDobivaRedakZaNeispravno(t *testing.T) {
	danas := pocetakDana(time.Now().In(models.Zagreb))
	for _, prebrojano := range []float64{95, 0} {
		r := novoRacunalo(t, "ured")
		id := neispravnoUSkladistu(t, r, danas.AddDate(0, 0, -10))
		p, err := r.s.PredlozakPopisa(r.ctx, r.sk.ID, danas)
		moraProci(t, err)
		p.Stavke = slices.DeleteFunc(p.Stavke, func(st models.PopisnaStavka) bool { return st.Oblik == models.OblikNeispravno })
		postaviPrebrojano(t, p, id, models.OblikPrazno, prebrojano)
		moraProci(t, r.s.SpremiPopis(r.ctx, r.u, r.prava, p))

		nacrt, err := r.s.Popis(r.ctx, p.ID)
		moraProci(t, err)
		if ima := prebrojanoVrste(nacrt, id); !reflect.DeepEqual(ima, map[string]float64{models.OblikPrazno: prebrojano, models.OblikPunjeno: 0, models.OblikNeispravno: 10}) {
			t.Errorf("nacrt: %v", ima)
		}
		err = r.s.ZakljuciPopis(r.ctx, r.u, r.prava, p.ID)
		if prebrojano == 0 {
			if err == nil {
				t.Error("prazna inventura je zaključena i izbrisala je robu")
			}
			r.moraStajati(t, "prazna inventura", r.sk, id, map[string]float64{models.OblikPrazno: 100, models.OblikNeispravno: 10})
			continue
		}
		moraProci(t, err)
		r.moraStajati(t, "poslije zaključenja", r.sk, id, map[string]float64{models.OblikPrazno: 95, models.OblikNeispravno: 10})
	}
}

// Redak za neispravno dolazi iza ostalih redaka svoje vrste, i to samo kad
// ga po knjizi ima, a nacrt ga još nema
func TestDodajNeispravno(t *testing.T) {
	s := func(vrsta, oblik string, k float64) models.PopisnaStavka {
		return models.PopisnaStavka{VrstaID: vrsta, Oblik: oblik, Utvrdjeno: k, Knjizno: k}
	}
	prazno, napunjeno, neispravno := models.OblikPrazno, models.OblikPunjeno, models.OblikNeispravno
	stavke := []models.PopisnaStavka{s("a", prazno, 1), s("a", napunjeno, 2), s("b", prazno, 3), s("c", prazno, 4), s("c", neispravno, 0), s("d", "", 5)}
	dodan := s("a", neispravno, 7)
	dodan.Dodano = true
	ima := dodajNeispravno(stavke, map[string]float64{"a|" + neispravno: 7, "b|" + neispravno: 0, "c|" + neispravno: 8, "nema|" + neispravno: 9, "d|": 5})
	ocekivano := []models.PopisnaStavka{s("a", prazno, 1), s("a", napunjeno, 2), dodan, s("b", prazno, 3), s("c", prazno, 4), s("c", neispravno, 0), s("d", "", 5)}
	if !reflect.DeepEqual(ima, ocekivano) {
		t.Errorf("%+v, očekivano %+v", ima, ocekivano)
	}
}

// Vrsta kojih u nacrtu nema, a po knjizi ih ima, dolaze na svoje mjesto u
// katalogu, sa svim oblicima i s oznakom. Ostale se ne dodaju.
func TestDodajVrste(t *testing.T) {
	s := func(vrsta, oblik string, k float64, dodano bool) models.PopisnaStavka {
		return models.PopisnaStavka{VrstaID: vrsta, Oblik: oblik, Utvrdjeno: k, Knjizno: k, Dodano: dodano}
	}
	const prazno, napunjeno, neispravno = models.OblikPrazno, models.OblikPunjeno, models.OblikNeispravno
	v := func(id string, oblici []string, po map[string]float64) models.StanjeVrste {
		return models.StanjeVrste{Vrsta: models.VrstaSredstva{ID: id, Oblici: oblici}, PoOblicima: po}
	}
	stanje := []models.StanjeVrste{v("a", nil, map[string]float64{"": 4}), v("b", praznoINapunjeno(), map[string]float64{prazno: -30, napunjeno: 30, neispravno: 2}),
		v("c", nil, map[string]float64{"": 0}), v("d", nil, map[string]float64{"": 7}), v("e", nil, map[string]float64{"": -1})}
	nacrt := []models.PopisnaStavka{s("a", "", 1, false), s("d", "", 0, false), s("obrisana", "", 3, false)}
	ocekivano := []models.PopisnaStavka{s("a", "", 1, false), s("b", prazno, -30, true), s("b", napunjeno, 30, true), s("b", neispravno, 2, true),
		s("d", "", 0, false), s("e", "", -1, true), s("obrisana", "", 3, false)}
	if ima := dodajVrste(nacrt, stanje); !reflect.DeepEqual(ima, ocekivano) {
		t.Errorf("%+v, očekivano %+v", ima, ocekivano)
	}
	if ima := dodajVrste(nacrt[:1], stanje[:1]); !reflect.DeepEqual(ima, nacrt[:1]) {
		t.Errorf("ničega za dodati: %+v", ima)
	}
}

// Vrsta je zaprimljena poslije spremanja nacrta. Otvoren nacrt i tablica za
// Glavni centar je pokazuju, a zaključenje kaže da nedostaje dok se nacrt s njom
// ne spremi. Zaključena inventura se ne mijenja, a otključana je opet nacrt.
func TestMtsVrstaIzvanNacrta(t *testing.T) {
	r := novoRacunalo(t, "ured")
	danas := pocetakDana(time.Now().In(models.Zagreb))
	r.zahvat(t, r.sk, Zahvat{Vrsta: models.PrometPrimka, VrstaID: "lopata", Kolicina: 12, Datum: danas.AddDate(0, 0, -3)})
	p := &models.Popis{SkladisteID: r.sk.ID, Dan: danas, Stavke: []models.PopisnaStavka{{VrstaID: "lopata", Utvrdjeno: 11, Knjizno: 12}}}
	moraProci(t, r.s.SpremiPopis(r.ctx, r.u, r.prava, p))
	vrste := vrsteZaPodjelu(t, r, praznoINapunjeno())
	r.zahvat(t, r.sk, Zahvat{Vrsta: models.PrometPrimka, VrstaID: vrste[1], Oblik: models.OblikPunjeno, Kolicina: 6, Datum: danas.AddDate(0, 0, -1)})
	provjeri := func(kad string, uNacrtu map[string]float64, uTablici float64) *models.Popis {
		t.Helper()
		q, err := r.s.Popis(r.ctx, p.ID)
		moraProci(t, err)
		if ima := prebrojanoVrste(q, vrste[1]); !maps.Equal(ima, uNacrtu) {
			t.Errorf("%s: u inventuri %v, očekivano %v", kad, ima, uNacrtu)
		}
		tablica, err := r.s.TablicaSkladista(r.ctx, r.sk.ID, danas)
		moraProci(t, err)
		if k := tablica.StanjeU(r.sk.ID, vrste[1]); k != uTablici {
			t.Errorf("%s: u tablici za Glavni centar %v, očekivano %v", kad, k, uTablici)
		}
		return q
	}
	odbijeno := func(kad string) {
		t.Helper()
		err := r.s.ZakljuciPopis(r.ctx, r.u, r.prava, p.ID)
		if err == nil || err.Error() != "U nacrtu nisu upisane vrste kojih po knjizi ima: Probne vreće (napunjeno) 6 kom. Klikni „Uredi”, prebroji dodane retke i spremi, pa inventuru zaključi ponovno." {
			t.Errorf("%s: %v", kad, err)
		}
		r.moraStajati(t, kad, r.sk, "lopata", map[string]float64{models.OblikOsnovni: 12})
	}
	dodano := map[string]float64{models.OblikPrazno: 0, models.OblikPunjeno: 6}
	odbijeno("nacrt bez vrste")
	q := provjeri("otvoren nacrt", dodano, 6)
	for _, st := range q.Stavke {
		if st.Dodano != (st.VrstaID == vrste[1]) {
			t.Errorf("oznaka uz %s (%s): %v", st.VrstaNaziv, st.Oblik, st.Dodano)
		}
	}
	postaviPrebrojano(t, q, vrste[1], models.OblikPunjeno, 5)
	moraProci(t, r.s.SpremiPopis(r.ctx, r.u, r.prava, q))
	moraProci(t, r.s.ZakljuciPopis(r.ctx, r.u, r.prava, p.ID))
	r.moraStajati(t, "poslije zaključenja", r.sk, vrste[1], map[string]float64{models.OblikPunjeno: 5})
	r.moraStajati(t, "poslije zaključenja", r.sk, "lopata", map[string]float64{models.OblikOsnovni: 11})
	provjeri("zaključena", map[string]float64{models.OblikPrazno: 0, models.OblikPunjeno: 5}, 5)

	// vrsta upisana unatrag poslije zaključenja ne mijenja zaključenu inventuru
	r.zahvat(t, r.sk, Zahvat{Vrsta: models.PrometPrimka, VrstaID: vrste[0], Oblik: models.OblikPrazno, Kolicina: 8, Datum: danas.AddDate(0, 0, -2)})
	ima := func() bool {
		q, err := r.s.Popis(r.ctx, p.ID)
		moraProci(t, err)
		return len(prebrojanoVrste(q, vrste[0])) > 0
	}
	if ima() {
		t.Error("zaključena inventura dobila je novi redak")
	}
	moraProci(t, r.s.OtkljucajPopis(r.ctx, r.u, glavniAdmin, p.ID))
	if !ima() {
		t.Error("otključana inventura nema vrstu upisanu unatrag")
	}
	if err := r.s.ZakljuciPopis(r.ctx, r.u, r.prava, p.ID); err == nil || !strings.Contains(err.Error(), "(prazno) 8 kom") {
		t.Errorf("zaključenje otključane bez vrste upisane unatrag: %v", err)
	}
}

// Kad se katalog ili promet ne daju pročitati, knjiga prometa i inventura
// javljaju grešku, a ne prikazuju krivi oblik ili prazno stanje
func TestMtsPrikazBezKatalogaIliStanja(t *testing.T) {
	for _, sl := range []struct {
		ime, kvar string
	}{{"katalog", `ALTER TABLE mts_vrste RENAME COLUMN napomena TO drugo`}, {"promet", `ALTER TABLE mts_promet RENAME TO drugo`}} {
		t.Run(sl.ime, func(t *testing.T) {
			r := novoRacunalo(t, "ured")
			id := neispravnoUSkladistu(t, r, pocetakDana(time.Now().In(models.Zagreb)))
			p := r.inventura(t, r.sk, id, pocetakDana(time.Now().In(models.Zagreb)), nil)
			_, err := r.baza.Exec(sl.kvar)
			moraProci(t, err)
			if promet, err := r.s.Promet(r.ctx, repository.FiltarPrometa{VrstaID: id}); err == nil {
				t.Errorf("knjiga prometa bez greške, redaka %d", len(promet))
			}
			if _, err := r.s.Popis(r.ctx, p.ID); err == nil {
				t.Error("nacrt inventure bez greške")
			}
			if _, err := r.s.TablicaSkladista(r.ctx, r.sk.ID, p.Dan); err == nil {
				t.Error("tablica za Glavni centar bez greške")
			}
			if err := r.s.ZakljuciPopis(r.ctx, r.u, r.prava, p.ID); err == nil {
				t.Error("inventura je zaključena bez knjižnog stanja")
			}
		})
	}
}

// drugoSkladiste upisuje još jedno skladište na računalo
func drugoSkladiste(t *testing.T, r *racunalo) *models.Skladiste {
	t.Helper()
	sk := &models.Skladiste{Sektor: "B", AreaID: 34, Naziv: "Skladište Ribnjak", Aktivno: true}
	moraProci(t, r.s.SpremiSkladiste(r.ctx, r.prava, sk))
	return sk
}

// Stavke se zbrajaju ili razdvajaju samo vrsti koja se sada vodi drukčije;
// ostale, i one kojih nema u katalogu, ostaju kakve jesu
func TestStavkePoOblicima(t *testing.T) {
	vrste := map[string]models.VrstaSredstva{
		"vrece":  {ID: "vrece", Oblici: praznoINapunjeno()},
		"lopata": {ID: "lopata"},
	}
	stavka := func(id, oblik string, k float64, napomena string) models.PopisnaStavka {
		return models.PopisnaStavka{VrstaID: id, Oblik: oblik, Utvrdjeno: k, Knjizno: k + 1, Potrebno: 2, Napomena: napomena}
	}
	nula := models.PopisnaStavka{VrstaID: "vrece", Oblik: models.OblikPunjeno}
	zbroj := func(napomena string) models.PopisnaStavka {
		return models.PopisnaStavka{VrstaID: "lopata", Utvrdjeno: 7, Knjizno: 9, Potrebno: 4, Napomena: napomena}
	}
	for _, sl := range []struct {
		ime               string
		stavke, ocekivano []models.PopisnaStavka
	}{
		{"kako se i vodi", []models.PopisnaStavka{stavka("vrece", models.OblikPrazno, 5, "a"), stavka("lopata", "", 3, "")},
			[]models.PopisnaStavka{stavka("vrece", models.OblikPrazno, 5, "a"), stavka("lopata", "", 3, "")}},
		{"nije u katalogu", []models.PopisnaStavka{stavka("nema", models.OblikPrazno, 5, "")}, []models.PopisnaStavka{stavka("nema", models.OblikPrazno, 5, "")}},
		{"razdvoji", []models.PopisnaStavka{stavka("vrece", "", 5, "a"), stavka("lopata", "", 3, "")},
			[]models.PopisnaStavka{stavka("vrece", models.OblikPrazno, 5, "a"), nula, stavka("lopata", "", 3, "")}},
		{"zbroji, obje napomene", []models.PopisnaStavka{stavka("lopata", models.OblikPrazno, 5, "a"), stavka("lopata", models.OblikPunjeno, 2, "b")},
			[]models.PopisnaStavka{zbroj("a; b")}},
		{"zbroji, ista napomena", []models.PopisnaStavka{stavka("lopata", models.OblikPrazno, 5, "a"), stavka("lopata", models.OblikPunjeno, 2, "a")},
			[]models.PopisnaStavka{zbroj("a")}},
		{"zbroji, druga napomena", []models.PopisnaStavka{stavka("lopata", models.OblikPrazno, 5, ""), stavka("lopata", models.OblikPunjeno, 2, "b")},
			[]models.PopisnaStavka{zbroj("b")}},
	} {
		if ima := stavkePoOblicima(sl.stavke, vrste); !reflect.DeepEqual(ima, sl.ocekivano) {
			t.Errorf("%s: %+v, očekivano %+v", sl.ime, ima, sl.ocekivano)
		}
	}
}

// Kad se zaliha ne da pročitati, podjela se ne isključuje: javlja se greška
func TestMtsIskljucivanjeBezCitanjaZalihe(t *testing.T) {
	r := novoRacunalo(t, "ured")
	_, err := r.baza.Exec(`ALTER TABLE mts_promet RENAME TO mts_promet_drugo`)
	moraProci(t, err)
	if err := r.podjela(t, "jumbo-vrece", false); err == nil || strings.Contains(err.Error(), "nije spremljena") {
		t.Errorf("isključivanje bez čitanja zalihe: %v", err)
	}
	if v, err := r.s.Vrsta(r.ctx, "jumbo-vrece"); err != nil || !v.ImaOblike() {
		t.Errorf("podjela je ipak isključena: %+v, %v", v, err)
	}
}

// Kad se knjižno stanje za inventuru ne može pročitati, sloziStavke vraća
// grešku i ne mijenja stavke popisa.
func TestMtsSloziStavkeGreskaStanja(t *testing.T) {
	r := novoRacunalo(t, "ured")
	dan := pocetakDana(time.Now().In(models.Zagreb))
	p := &models.Popis{
		ID:          "popis-proba",
		SkladisteID: r.sk.ID,
		Dan:         dan,
		Stavke: []models.PopisnaStavka{
			{VrstaID: "lopata", Oblik: models.OblikOsnovni, Utvrdjeno: 5, Knjizno: 4},
		},
	}
	izvorne := slices.Clone(p.Stavke)
	if _, err := r.baza.Exec(`ALTER TABLE mts_promet RENAME TO mts_promet_drugo`); err != nil {
		t.Fatal(err)
	}
	vrste, stanje, err := r.s.sloziStavke(r.ctx, p)
	if err == nil {
		t.Fatal("sloziStavke bez tablice prometa je prošlo")
	}
	if vrste != nil || stanje != nil {
		t.Errorf("pri grešci očekivani nil rezultati, dobiveno vrste=%v stanje=%v", vrste, stanje)
	}
	if !reflect.DeepEqual(p.Stavke, izvorne) {
		t.Errorf("stavke popisa su promijenjene pri grešci: %+v", p.Stavke)
	}
}
