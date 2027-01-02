package web

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
)

// Ispravci koji se ne vide, na kartici Knjiga verzija: ispravci i brisanja
// koji su spremljeni, a zapis ih ne pokazuje jer sat na jednom od računala
// nije bio točan. Administrator ih usporedi s onim što se vidi, pa zapis
// ispravi ponovno ili ispravak označi pregledanim. Pokazuju se samo polja
// nabrojana u poljaIspravka; lozinka, ključ i potpis nikad nisu među njima.

// oblikIspravka kaže kako se vrijednost iz sadržaja piše na popisu
type oblikIspravka int

const (
	kaoTekst oblikIspravka = iota
	kaoDaNe
	kaoVrijeme
	kaoDan
	kaoLetva            // oznaka letve, piše se njezino ime
	kaoOsoba            // oznaka računa, piše se ime osobe
	kaoVodostajOcitanja // vodostaj očitanja: kota u m n. J. m. uz jedinicu „m”, inače cm
	kaoVodostajIliKota  // vodostaj bez jedinice u zapisu: kota u m n. J. m. po rasponu, inače cm
)

type poljeIspravka struct {
	kljuc, naziv string
	oblik        oblikIspravka
	ime          bool // po ovom se polju zapis prepoznaje, pa stoji u stupcu Zapis
}

// poljaIspravka su polja koja popis smije pokazati, po vrsti zapisa. Vrsta
// koje ovdje nema pokazuje se bez sadržaja.
var poljaIspravka = map[string][]poljeIspravka{
	repository.EntityReadings: {
		{"station_id", "Letva", kaoLetva, true}, {"measured_at", "Izmjereno", kaoVrijeme, true},
		{"level_cm", "Vodostaj", kaoVodostajOcitanja, false}, {"temp_c", "Temperatura vode (°C)", kaoTekst, false},
		{"flow_m3s", "Protok (m³/s)", kaoTekst, false}, {"rain_mm", "Oborina (mm)", kaoTekst, false},
		{"observer", "Očitao", kaoTekst, false}, {"note", "Napomena", kaoTekst, false},
	},
	repository.EntityStations: {
		{"name", "Naziv", kaoTekst, true}, {"code", "Oznaka", kaoTekst, false}, {"watercourse", "Vodotok", kaoTekst, false},
		{"stationing", "Stacionaža", kaoTekst, false}, {"zero_datum", "Kota nule", kaoTekst, false},
	},
	repository.EntitySections: {
		{"code", "Oznaka", kaoTekst, true}, {"description", "Opis", kaoTekst, false}, {"length_km", "Duljina (km)", kaoTekst, false},
		{"notes", "Napomena", kaoTekst, false},
	},
	repository.EntityUsers: {
		{"full_name", "Ime i prezime", kaoTekst, true}, {"title", "Zvanje", kaoTekst, false}, {"org_name", "Ustanova", kaoTekst, false},
		{"phone", "Telefon", kaoTekst, false}, {"mobile_phone", "Mobitel", kaoTekst, false}, {"email", "E-pošta", kaoTekst, false},
		{"is_active", "Račun je aktivan", kaoDaNe, false}, {"is_global_admin", "Globalni administrator", kaoDaNe, false},
	},
	repository.EntityDuties: {
		{"user_id", "Osoba", kaoOsoba, true}, {"title", "Dužnost", kaoTekst, true}, {"sector_id", "Sektor", kaoTekst, false},
		{"area_id", "Branjeno područje", kaoTekst, false}, {"reason", "Razlog", kaoTekst, false},
		{"expires_at", "Vrijedi do", kaoVrijeme, false}, {"is_active", "Dužnost je aktivna", kaoDaNe, false},
	},
	repository.EntityJournals: {
		{"title", "Naziv", kaoTekst, true}, {"year", "Godina", kaoTekst, true}, {"contractor", "Izvođač", kaoTekst, false},
		{"supervisor", "Nadzor", kaoTekst, false}, {"zakljucio", "Ovjerio", kaoTekst, false}, {"zakljuceno_at", "Ovjereno", kaoVrijeme, false},
	},
	repository.EntityJournalSheets: {
		{"number", "Broj lista", kaoTekst, true}, {"date", "Datum", kaoDan, true}, {"conditions", "Prilike", kaoTekst, false},
		{"rating_note", "Napomena", kaoTekst, false},
	},
	repository.EntityJournalEntries: {
		{"number", "Broj upisa", kaoTekst, true}, {"date", "Datum", kaoDan, true}, {"section_code", "Dionica", kaoTekst, false},
		{"place", "Mjesto", kaoTekst, false}, {"text", "Tekst", kaoTekst, false}, {"voided", "Storniran", kaoDaNe, false},
	},
	repository.EntityDezurstva: {
		{"user_name", "Dežurni operater", kaoTekst, true}, {"od", "Od", kaoVrijeme, true}, {"do", "Do", kaoVrijeme, false},
		{"mjesto", "Mjesto", kaoTekst, false}, {"napomena", "Napomena", kaoTekst, false},
	},
	repository.EntityPrijave: {
		{"naslov", "Naslov", kaoTekst, true}, {"datum", "Datum", kaoDan, true}, {"ime", "Prijavio", kaoTekst, false},
		{"opis", "Opis", kaoTekst, false}, {"dionica_code", "Dionica", kaoTekst, false}, {"rijesio", "Riješio", kaoTekst, false},
	},
	repository.EntityVodocuvarski: {
		{"ime", "Vodočuvar", kaoTekst, true}, {"datum", "Datum", kaoDan, true}, {"opis", "Opis", kaoTekst, false},
		{"zapazanja", "Zapažanja", kaoTekst, false}, {"naredbe", "Naredbe", kaoTekst, false},
	},
	repository.EntityZadaci: {
		{"tekst", "Zadatak", kaoTekst, true}, {"zadao", "Zadao", kaoTekst, false}, {"obavljeno", "Obavljeno", kaoTekst, false},
	},
	repository.EntityAkti: {
		{"broj", "Broj", kaoTekst, true}, {"godina", "Godina", kaoTekst, true}, {"station_name", "Letva", kaoTekst, true},
		{"vodostaj_cm", "Vodostaj", kaoVodostajIliKota, false}, {"vrijedi", "Vrijedi", kaoTekst, false}, {"napomena", "Napomena", kaoTekst, false},
		{"ovjerio", "Ovjerio", kaoTekst, false},
	},
	repository.EntityEpisodes: {
		{"section_code", "Dionica", kaoTekst, true}, {"started_at", "Početak", kaoVrijeme, true}, {"ended_at", "Kraj", kaoVrijeme, false},
		{"peak_cm", "Najviši vodostaj", kaoVodostajIliKota, false}, {"note", "Napomena", kaoTekst, false},
	},
	repository.EntityContractors: {
		{"name", "Naziv", kaoTekst, true}, {"address", "Adresa", kaoTekst, false}, {"phone", "Telefon", kaoTekst, false},
		{"email", "E-pošta", kaoTekst, false}, {"contact", "Osoba za kontakt", kaoTekst, false}, {"notes", "Napomena", kaoTekst, false},
		{"active", "Aktivna", kaoDaNe, false},
	},
	repository.EntityStructures: {
		{"name", "Naziv", kaoTekst, true}, {"code", "Oznaka", kaoTekst, false}, {"capacity_text", "Kapacitet", kaoTekst, false},
		{"start_text", "Uključenje", kaoTekst, false}, {"stop_text", "Isključenje", kaoTekst, false}, {"notes", "Napomena", kaoTekst, false},
	},
	repository.EntityWatercourses: {
		{"name", "Naziv", kaoTekst, true}, {"official_name", "Službeni naziv", kaoTekst, false}, {"length_km", "Duljina (km)", kaoTekst, false},
		{"notes", "Napomena", kaoTekst, false},
	},
	repository.EntitySluzbe: {
		{"naziv", "Naziv", kaoTekst, true}, {"phone", "Telefon", kaoTekst, false}, {"email", "E-pošta", kaoTekst, false},
		{"napomena", "Napomena", kaoTekst, false},
	},
	repository.EntityPrimatelji: {
		{"naziv", "Naziv", kaoTekst, true}, {"email", "E-pošta", kaoTekst, false}, {"skupina", "Skupina", kaoTekst, false},
		{"aktivan", "Aktivan", kaoDaNe, false},
	},
	repository.EntityMtsPromet: {
		{"datum", "Datum", kaoDan, true}, {"dokument", "Dokument", kaoTekst, true}, {"kolicina", "Količina", kaoTekst, false},
		{"mjesto", "Mjesto", kaoTekst, false}, {"preuzeo", "Preuzeo", kaoTekst, false}, {"napomena", "Napomena", kaoTekst, false},
	},
	repository.EntityMtsSkladista: {
		{"naziv", "Naziv", kaoTekst, true}, {"adresa", "Adresa", kaoTekst, false}, {"aktivno", "Aktivno", kaoDaNe, false},
		{"napomena", "Napomena", kaoTekst, false},
	},
}

// najviseIspravaka je koliko se ispravaka pokaže odjednom, najnoviji prvi
const najviseIspravaka = 100

// najduljiTekstIspravka je koliko se slova jednog polja pokaže
const najduljiTekstIspravka = 200

// PopisIspravaka je popis ispravaka koji se ne vide, za karticu Knjiga
// verzija
type PopisIspravaka struct {
	Redci  []RedakNestalog
	Ukupno int
}

// RedakNestalog je jedan ispravak koji se ne vidi
type RedakNestalog struct {
	VersionID    string
	Vrsta, Ime   string
	Vidi, Pisalo []string // redci usporedbe, isti broj polja s obje strane
	Kad, Cvor    string
	SatNaprijed  bool // vidljiva verzija je više od dana ispred sata, pa umjesto gumba stoji uputa
}

// Razlozi uz popis i oznaku; točan razlog ide samo u zapisnik (zaZapisnik)
const (
	popisSeNeCita   = "program nije uspio pročitati podatke iz baze. Pokušaj ponovno za nekoliko minuta. Ako se ponovi, točan razlog stoji u zapisniku programa."
	oznakaNijeUBazi = "program nije uspio upisati oznaku u bazu. Pokušaj ponovno za nekoliko minuta. Ako se ponovi, točan razlog stoji u zapisniku programa."
)

// zaZapisnik je greška bez ičega iz sadržaja zapisa: poruka o nečitljivom
// vremenu ili polju ponavlja što u njemu piše, a to može biti osobni podatak
func zaZapisnik(err error) error {
	var vrijeme *time.ParseError
	var polje *json.UnmarshalTypeError
	var oblik *json.SyntaxError
	if errors.As(err, &vrijeme) || errors.As(err, &polje) || errors.As(err, &oblik) {
		return errors.New("sadržaj zapisa se ne da pročitati")
	}
	return err
}

// brojIspravaka je koliko je ispravaka na popisu; kad se to ne da pročitati,
// 0, a razlog je u zapisniku i na stranici Održavanje baze
func brojIspravaka(ctx context.Context, db *sql.DB, rec *ledger.Recorder) int {
	if db == nil || rec == nil {
		return 0
	}
	svi, err := repository.NestaliIspravci(ctx, db, rec)
	if err != nil {
		log.Printf("Ispravci koji se ne vide: %v", zaZapisnik(err))
	}
	return len(svi)
}

// glavnoIspravaka i savjetIspravaka su upozorenje administratoru na kartici
// Sustav i na stranici Stanje razmjene
func glavnoIspravaka(n int) string {
	return fmt.Sprintf("Ispravaka koji se ne vide: %s.", brojHR(n))
}

const (
	savjetIspravaka = "Pregledaj ih u Održavanju baze."
	putIspravaka    = "/administracija/baza#baz-ispravci"
)

// slozeniPopis čita nestale ispravke i slaže ih za stranicu
func slozeniPopis(ctx context.Context, db *sql.DB, rec *ledger.Recorder, sada time.Time) (PopisIspravaka, error) {
	svi, err := repository.NestaliIspravci(ctx, db, rec)
	p := PopisIspravaka{Ukupno: len(svi)}
	imena := imenaOznaka{ctx: ctx, db: db}
	for _, n := range svi[:min(len(svi), najviseIspravaka)] {
		p.Redci = append(p.Redci, redakNestalog(n, imena, sada))
	}
	return p, err
}

func redakNestalog(n repository.NestaoIspravak, imena imenaOznaka, sada time.Time) RedakNestalog {
	v := n.Ispravak
	r := RedakNestalog{VersionID: v.VersionID, Vrsta: vrstaIspravka(v.Entity), Kad: satRacunala(v.CreatedAt), Cvor: v.NodeID}
	oznaka, _ := ledger.VrijemeOznake(v.Supersedes) // oznaka iz knjige je ispravna
	r.SatNaprijed = oznaka.After(sada.Add(24 * time.Hour))
	r.Ime = imeIspravka(n, imena)
	r.Vidi, r.Pisalo = usporedba(n, imena)
	return r
}

// imeIspravka je po čemu se zapis prepoznaje: iz onoga što se vidi, a kad je
// ono obrisano, iz ispravka
func imeIspravka(n repository.NestaoIspravak, imena imenaOznaka) string {
	sadrzaj := sadrzajIspravka(n.Vidljiva)
	if n.Vidljiva.Archived {
		sadrzaj = sadrzajIspravka(n.Ispravak)
	}
	var dijelovi []string
	for _, p := range poljaIspravka[n.Ispravak.Entity] {
		if t := imena.tekst(p.oblik, sadrzaj[p.kljuc]); p.ime && t != "" {
			dijelovi = append(dijelovi, t)
		}
	}
	return strings.Join(dijelovi, ", ")
}

// usporedba su redci „što se vidi” i „što je pisalo”: polja po kojima se
// razlikuju, a uz brisanje rečenica da je zapis obrisan. Razlika u polju
// koje popis ne pokazuje spomene se bez sadržaja.
func usporedba(n repository.NestaoIspravak, imena imenaOznaka) (vidi, pisalo []string) {
	switch {
	case n.Ispravak.Archived:
		return []string{"Zapis se vidi."}, []string{"Zapis je bio obrisan."}
	case n.Vidljiva.Archived:
		vidi = []string{"Zapis je obrisan."}
	}
	razlika := repository.RazlikaZapisa(n.Ispravak, n.Vidljiva)
	x, y := sadrzajIspravka(n.Vidljiva), sadrzajIspravka(n.Ispravak)
	for _, p := range poljaIspravka[n.Ispravak.Entity] {
		if !razlikaPolja(p, razlika) {
			continue
		}
		obrisiRazlikuPolja(p, razlika)
		if !n.Vidljiva.Archived {
			vidi = append(vidi, redakPolja(p, x, imena))
		}
		pisalo = append(pisalo, redakPolja(p, y, imena))
	}
	switch {
	case len(razlika) == 0 || n.Vidljiva.Archived:
	case len(pisalo) == 0:
		pisalo = []string{"Razlikuju se podaci koji se ovdje ne pokazuju."}
	default:
		pisalo = append(pisalo, "Razlikuju se i podaci koji se ovdje ne pokazuju.")
	}
	return vidi, pisalo
}

// razlikaPolja javlja razlikuje li se polje p (za vodostaj očitanja i njegova
// jedinica) između vidljive verzije i ispravka.
func razlikaPolja(p poljeIspravka, razlika map[string]bool) bool {
	return razlika[p.kljuc] || (p.oblik == kaoVodostajOcitanja && razlika["jedinica"])
}

// obrisiRazlikuPolja miče ključ polja p iz skupa razlika, a uz vodostaj
// očitanja i jedinicu jer je već prikazana uz broj.
func obrisiRazlikuPolja(p poljeIspravka, razlika map[string]bool) {
	delete(razlika, p.kljuc)
	if p.oblik == kaoVodostajOcitanja {
		delete(razlika, "jedinica")
	}
}

func redakPolja(p poljeIspravka, sadrzaj map[string]any, imena imenaOznaka) string {
	t := tekstPolja(p, sadrzaj, imena)
	if t == "" {
		t = "nije upisano"
	}
	return p.naziv + ": " + t
}

// tekstPolja piše vrijednost jednog polja ispravka, uz jedinicu očitanja kad
// je vodostaj mogao biti upisan kao kota u m n. J. m.
func tekstPolja(p poljeIspravka, sadrzaj map[string]any, imena imenaOznaka) string {
	switch p.oblik {
	case kaoVodostajOcitanja:
		return tekstVodostaja(sadrzaj[p.kljuc], sadrzaj["jedinica"] == models.JedinicaM, false)
	case kaoVodostajIliKota:
		return tekstVodostaja(sadrzaj[p.kljuc], false, true)
	}
	return imena.tekst(p.oblik, sadrzaj[p.kljuc])
}

// tekstVodostaja oblikuje broj vodostaja u m n. J. m. ili cm kao drugdje u
// programu; necijeli ili nepoznat unos vraća kroz obicanTekst.
func tekstVodostaja(x any, jedinicaM, poRasponu bool) string {
	n, ok := x.(json.Number)
	if !ok {
		return obicanTekst(x)
	}
	cm, err := strconv.Atoi(n.String())
	if err != nil {
		return obicanTekst(x)
	}
	if (jedinicaM || poRasponu) && models.JeKota(cm) {
		return models.KotaTekst(cm)
	}
	return strconv.Itoa(cm) + " cm"
}

func sadrzajIspravka(v ledger.Version) map[string]any {
	d := json.NewDecoder(strings.NewReader(string(v.Payload)))
	d.UseNumber() // 1000000 se ne piše kao 1e+06
	var m map[string]any
	_ = d.Decode(&m) // nečitljiv sadržaj nema polja
	return m
}

// imenaOznaka piše vrijednost polja riječima za čovjeka
type imenaOznaka struct {
	ctx context.Context
	db  *sql.DB
}

func (i imenaOznaka) tekst(oblik oblikIspravka, x any) string {
	switch oblik {
	case kaoDaNe:
		if x == true {
			return "da"
		}
		return "ne"
	case kaoVrijeme:
		return vrijemePolja(x, satRacunala)
	case kaoDan:
		return vrijemePolja(x, func(t time.Time) string { return t.In(models.Zagreb).Format("2. 1. 2006.") })
	case kaoLetva:
		return i.ime(`SELECT name FROM stations WHERE id = ?`, x)
	case kaoOsoba:
		return i.ime(`SELECT full_name FROM users WHERE id = ?`, x)
	}
	return obicanTekst(x)
}

func (i imenaOznaka) ime(upit string, x any) string {
	oznaka, _ := x.(string)
	var ime string
	if err := i.db.QueryRowContext(i.ctx, upit, oznaka).Scan(&ime); err != nil {
		return "" // obrisana letva ili osoba nema imena
	}
	return ime
}

func vrijemePolja(x any, oblik func(time.Time) string) string {
	s, _ := x.(string)
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return s // dan bez sata ostaje kako je upisan
	}
	return oblik(t)
}

// obicanTekst: broj s decimalnim zarezom i tekst skraćen na mjeru; popis i
// drugi složeni sadržaj se ne pokazuju
func obicanTekst(x any) string {
	switch t := x.(type) {
	case json.Number:
		return strings.Replace(t.String(), ".", ",", 1)
	case bool:
		return strconv.FormatBool(t)
	case string:
		if slova := []rune(strings.TrimSpace(t)); len(slova) > najduljiTekstIspravka {
			return string(slova[:najduljiTekstIspravka]) + "…"
		}
		return strings.TrimSpace(t)
	}
	return ""
}

// opisZaZapisnik je vrsta zapisa i vrijeme ispravka, bez ijedne vrijednosti
// iz sadržaja
func (h *DBMaintHandler) opisZaZapisnik(ctx context.Context, oznaka string) string {
	v, err := h.rec.Verzije(ctx, []string{oznaka})
	if err != nil || len(v) == 0 {
		return "vrsta zapisa se ne da pročitati"
	}
	return vrstaIspravka(v[0].Entity) + ", " + satRacunala(v[0].CreatedAt)
}

// vrstaIspravka je vrsta zapisa riječima; vrsta koju program ne zna ostaje
// pod imenom iz knjige
func vrstaIspravka(entitet string) string {
	if naziv := naziviVrstaKnjige[entitet]; naziv != "" {
		return naziv
	}
	return entitet
}

// HandleIspravakPregledan miče nestao ispravak s popisa. Ruta ide kroz
// samoNaCvoru, kao i brisanje neispravnih zapisa: oznaka vrijedi samo za ovo
// računalo, a sažimanje ispravak poslije smije obrisati.
func (h *DBMaintHandler) HandleIspravakPregledan(w http.ResponseWriter, r *http.Request) {
	oznaka := r.FormValue("version_id")
	tko := opisOsobe(prijavljeni(r))
	err := h.rec.OznaciPregledanim(r.Context(), oznaka, tko)
	switch {
	case errors.Is(err, ledger.ErrNijeNestao):
		redirectWith(w, r, "/administracija/baza", "error", "Ispravka više nema na popisu: zapis je u međuvremenu ponovno ispravljen ili je ispravak već pregledan.")
	case err != nil:
		log.Printf("Ispravci koji se ne vide: oznaka nije upisana: %v", zaZapisnik(err))
		redirectWith(w, r, "/administracija/baza", "error", "Ispravak nije označen pregledanim: "+oznakaNijeUBazi)
	default:
		log.Printf("Knjiga verzija: %s je s adrese %s označio pregledanim ispravak: %s", tko, klijentIz(r), h.opisZaZapisnik(r.Context(), oznaka))
		redirectWith(w, r, "/administracija/baza", "success", "Ispravak je označen pregledanim.")
	}
}
