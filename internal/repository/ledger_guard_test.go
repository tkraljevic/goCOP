package repository

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Sinkronizirane tablice: svaki upis u njih mora ostaviti verziju u knjizi.
// Test čita izvorni kod repozitorija i pada ako datoteka mijenja neku od njih
// bez ijednog poziva Recordera — repozitorij koji zaobiđe knjigu ne prolazi.
func TestUpisiUSinkroniziraneTabliceIduKrozRecorder(t *testing.T) {
	// section_stations, section_structures i section_territories su kazala
	// izvedena iz dionice i ne putuju zasebno
	synced := []string{"sectors", "areas", "org_terms", "contractors", "contractor_assignments", "stations", "sections", "watercourses",
		"counties", "municipalities", "settlements", "users", "duties",
		"structures", "readings", "role_modules", "user_modules",
		"maintained_waters", "work_items", "journals", "journal_sheets", "journal_entries",
		"odbacena_ocitanja", "propisi", "propisi_izmjene", "propisi_potvrde", "cuvani_dani",
		"kvarovi_uredjaja"}

	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}

	// jedan prolaz kroz datoteku za sve tablice: izraz po tablici bio je
	// dvadesetak prolaza po datoteci, a uz race detector to su sekunde
	writes := regexp.MustCompile(`(?i)(?:INSERT INTO|UPDATE|DELETE FROM)\s+(` + strings.Join(synced, "|") + `)\b`)
	primjenaPise := map[string]bool{}
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		src, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		code := string(src)
		pise := map[string]bool{}
		upisi := writes.FindAllStringSubmatch(code, -1)
		for _, m := range upisi {
			pise[strings.ToLower(m[1])] = true
		}

		for _, table := range synced {
			if !pise[table] {
				continue
			}
			if datotekePrimjene[file] {
				primjenaPise[file] = true
				continue
			}
			if !strings.Contains(code, "rec.Record") && !strings.Contains(code, "rec.Archive") && !upisRacuna(code) && !zaboravUKnjizi(code) &&
				!samoOznakaIzdanja(code, len(upisi)) {
				t.Errorf("%s piše u tablicu %s, a nijednom ne poziva Recorder — verzija se ne bilježi", file, table)
			}
		}
	}
	// iznimka koja više ne treba ruši test, da popis ne zastari
	for file := range datotekePrimjene {
		if !primjenaPise[file] {
			t.Errorf("%s ne piše u sinkronizirane tablice ili je nema: maknuti je s popisa datotekePrimjene", file)
		}
	}
}

// upisRacuna: datoteka piše verziju preko UserRepository.zapisi ili
// arhiviraj, koji zovu Recorder i uz njega bilježe vlastitu verziju i
// potvrdu ključem mreže (user_repo.go). Samo metode UserRepository-ja.
func upisRacuna(code string) bool {
	return strings.Contains(code, "func (r *UserRepository)") &&
		(strings.Contains(code, "r.zapisi(ctx, tx, ") || strings.Contains(code, "r.arhiviraj(ctx, tx, "))
}

// zaboravUKnjizi: datoteka briše stara javna očitanja zajedno s njihovim
// verzijama u knjizi, u istoj transakciji (Recorder.ObrisiSVerzijama), i
// pamti obrisano u ogradi zaborava, pa se ništa ne vraća razmjenom ni
// obnovom (reading_zaborav.go). Brisanje je lokalno i namjerno ne stvara
// verziju.
func zaboravUKnjizi(code string) bool {
	return strings.Contains(code, "r.rec.ObrisiSVerzijama(") && strings.Contains(code, "UcitajZaboravljeno(")
}

// samoOznakaIzdanja: datoteka u očitanja upisuje samo praznu oznaku
// izdanja (reading_oznaka_izdanja.go). Oznaka kaže je li očitanje uloženo
// u arhivu ovog računala, upisuje je ulaganje bez verzije i ne putuje, pa
// ni njezino brisanje ne stvara verziju.
func samoOznakaIzdanja(code string, upisa int) bool {
	return upisa > 0 && strings.Count(code, "UPDATE readings SET izdanje = '' WHERE") == upisa
}

// datotekePrimjene su datoteke primjena po skupinama koje pišu u
// sinkronizirane tablice verzijama primljenima s drugog čvora. Verzije već
// postoje u knjizi, a stvaranje novih bi ih umnožilo među čvorovima, pa ih
// test ne gleda. Ostale datoteke primjene (apply.go, apply_akti.go,
// apply_obracun.go, apply_mreza.go) u te tablice ne pišu i test ih gleda kao
// svaku drugu datoteku. Skupina koja počne pisati u sinkroniziranu tablicu
// ide na ovaj popis, a datoteka koja prestane, s njega. reading_kota.go je
// ovdje jer površinu računa iz broja koji je već u knjizi (kota_cm): nova
// kota nule mijenja prikaz vodostaja, a ne upisano. user_privremene.go upisuje
// samo istek dužnosti koji svako računalo računa samo (PostaviIstek).
var datotekePrimjene = map[string]bool{
	"apply_organizacija.go": true,
	"apply_dodjelitelj.go":  true,
	"apply_registri.go":     true,
	"apply_hidrologija.go":  true,
	"apply_dnevnik.go":      true,
	"apply_propisi.go":      true,
	"reading_kota.go":       true,
	"user_privremene.go":    true,
}
