package svjeza

import (
	"database/sql"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"gocop/internal/arhiva"
	"gocop/internal/db"
	"gocop/internal/javnivodostaji"
	"gocop/internal/models"
)

// Nalaz pregleda #1123: gdje je u bazi ručno očitanje, vrijedi baza. Brojevi
// su izmišljeni.

// rucniUArhivi izgradi arhivu iz stabla i vrati vrijednosti ručnog niza
// letve proba i njegovog niza kvara, kao „dan sat:minuta=vrijednost” u UTC.
func rucniUArhivi(t *testing.T, koren string) map[string][]string {
	t.Helper()
	put := filepath.Join(t.TempDir(), "vodostaji.db")
	if _, err := arhiva.Izgradi(koren, put, "proba", nil); err != nil {
		t.Fatal(err)
	}
	a, err := sql.Open("sqlite", db.SamoZaCitanje(put))
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	out := map[string][]string{}
	for _, izvor := range []string{IzvorRucnog, arhiva.Kvarni(IzvorRucnog)} {
		v, err := stupac(a, `SELECT strftime('%d %H:%M', o.vrijeme, 'unixepoch') || '=' || CAST(o.vrijednost AS INTEGER)
			FROM ocitanja o JOIN nizovi n ON n.id = o.niz
			WHERE n.letva = 'proba' AND n.izvor = ? AND n.velicina = 'vodostaj' ORDER BY o.vrijeme`, izvor)
		if err != nil {
			t.Fatal(err)
		}
		out[izvor] = v
	}
	return out
}

// Staro ulaganje upisalo je bilješku arhive „procjena” uz ručno očitanje,
// a operater je očitanje poslije ispravio na pouzdano. Ponovno ulaganje
// staru bilješku ne briše, ali dok je očitanje u bazi, vrijedi baza:
// ispravljena vrijednost ostaje u ručnom nizu. Kad očitanja u bazi više
// nema, a vrijednost je ostala u stablu, opet vrijedi bilješka.
func TestStaraBiljeskaNeIzdvajaIspravljenoRucno(t *testing.T) {
	u, koren := cvor(t)
	kad := zg(2026, 11, 24, 7)
	upisi(t, u, "proba", javnivodostaji.Podrijetlo, zg(2026, 11, 24, 10), 210, nil, nil, "")
	rucno(t, u, "r1", kad, 205, "", "")
	biljeskaArhive(t, u, kad, "satni", models.BiljeskaProcjena)
	noc(t, u, zg(2026, 11, 25, 1))
	if g := izdvojeni(t, koren, kad); len(g) != 0 {
		t.Errorf("ispravljeno ručno izdvojeno je pod %v", g)
	}
	if a := rucniUArhivi(t, koren); !slices.Equal(a[IzvorRucnog], []string{"24 06:00=205"}) || len(a[arhiva.Kvarni(IzvorRucnog)]) != 0 {
		t.Errorf("arhiva: %v", a)
	}

	postavi(t, u, `DELETE FROM readings WHERE id = 'r1'`)
	noc(t, u, zg(2026, 12, 10, 1))
	if g := izdvojeni(t, koren, kad); !slices.Equal(g, []string{IzvorRucnog}) {
		t.Errorf("bilješka trenutka kojeg u bazi više nema: %v", g)
	}
}

// Dva ručna očitanja u istoj minuti, npr. izravno i preko objekta: u stablo
// ide zadnje upisano. Kad je zadnje pouzdano, ono ostaje u arhivi, iako je
// drugo procjena. Kad je zadnja procjena, minuta se izdvaja.
func TestRucnoIstaMinutaVrijediZadnjeUpisano(t *testing.T) {
	kad := zg(2026, 11, 24, 7)
	for _, sl := range []struct {
		ime            string
		procjenaZadnja bool
		izdvojeno, ruc []string
	}{
		{"pouzdano zadnje", false, nil, []string{"24 06:00=205"}},
		{"procjena zadnja", true, []string{IzvorRucnog}, nil},
	} {
		t.Run(sl.ime, func(t *testing.T) {
			u, koren := cvor(t)
			upisi(t, u, "proba", javnivodostaji.Podrijetlo, zg(2026, 11, 24, 10), 210, nil, nil, "")
			rucno(t, u, "objekt", kad, 200, "", "")
			rucno(t, u, "izravno", kad, 205, "", "")
			postavi(t, u, `UPDATE readings SET vrsta_biljeske = ? WHERE id = 'objekt'`, models.BiljeskaProcjena)
			zadnje := map[bool]string{false: "izravno", true: "objekt"}[sl.procjenaZadnja]
			postavi(t, u, `UPDATE readings SET updated_at = datetime('now', '+1 minute') WHERE id = ?`, zadnje)
			noc(t, u, zg(2026, 11, 25, 1))
			if g := izdvojeni(t, koren, kad); !slices.Equal(g, sl.izdvojeno) {
				t.Errorf("izdvojeno pod %v, želim %v", g, sl.izdvojeno)
			}
			if a := rucniUArhivi(t, koren); !slices.Equal(a[IzvorRucnog], sl.ruc) {
				t.Errorf("ručni niz u arhivi %v, želim %v", a[IzvorRucnog], sl.ruc)
			}
		})
	}
}

// Procjena u punoj minuti i pouzdano ručno pola minute poslije: u stablo
// idu obje sekunde, ali procjena je isključena. Popis kvarova drži minutu,
// pa redak procjene ne nastaje, jer bi izdvojio i pouzdano iz iste minute.
func TestRucnoProcjenaIPouzdanoIstaMinutaDrugaSekunda(t *testing.T) {
	u, koren := cvor(t)
	kad := zg(2026, 11, 24, 7)
	upisi(t, u, "proba", javnivodostaji.Podrijetlo, zg(2026, 11, 24, 10), 210, nil, nil, "")
	rucno(t, u, "procjena", kad, 200, "", "")
	rucno(t, u, "pouzdano", kad.Add(30*time.Second), 205, "", "")
	postavi(t, u, `UPDATE readings SET vrsta_biljeske = ? WHERE id = 'procjena'`, models.BiljeskaProcjena)
	noc(t, u, zg(2026, 11, 25, 1))
	if g := izdvojeni(t, koren, kad); len(g) != 0 {
		t.Errorf("izdvojeno pod %v", g)
	}
	if a := rucniUArhivi(t, koren); len(a[arhiva.Kvarni(IzvorRucnog)]) != 0 {
		t.Errorf("u nizu kvarova: %v", a[arhiva.Kvarni(IzvorRucnog)])
	}
}

// Ručno očitanje čije se vrijeme ne da pročitati ruši čitanje ručnih:
// popis kvarova zadrži stare retke bilješki i javi grešku.
func TestRetciBiljeskiNecitljivoVrijeme(t *testing.T) {
	u, _ := cvor(t)
	stari := []arhiva.KvarPrograma{redakBiljeske("proba", IzvorRucnog, zg(2026, 11, 1, 7), napomenaOcitanja+"procjena"),
		{Letva: "proba", Izvor: "hv-uzivo", Razlog: arhiva.RazlogSusjed}}
	upisi(t, u, "proba", javnivodostaji.Podrijetlo, zg(2026, 11, 24, 10), 210, nil, nil, "")
	postavi(t, u, `INSERT INTO readings (id, station_id, measured_at, level_cm, source, origin, created_at, updated_at)
		VALUES ('kvar', 'st-proba', 'nije vrijeme', 200, ?, '', datetime('now'), datetime('now'))`, models.ReadingSourceManual)
	got, err := u.retciBiljeski(stari)
	if err == nil || len(got) != 1 || got[0].Razlog != arhiva.RazlogBiljeska {
		t.Errorf("retci %v, greška %v", got, err)
	}
}

// Bilješke arhive koje se ne daju pročitati (nema tablice, vrijeme nije
// vrijeme) daju grešku, a popis kvarova zadrži stare retke bilješki.
func TestRetciBiljeskiArhiveKvarBaze(t *testing.T) {
	for ime, kvar := range map[string]string{
		"bez tablice": `DROP TABLE arhiva_biljeske`,
		"nečitljivo vrijeme": `INSERT INTO arhiva_biljeske (id, letva, velicina, korak, vrijeme, vrsta, created_at, updated_at)
			VALUES ('b', 'proba', 'vodostaj', 'satni', 'nije vrijeme', 'PROCJENA', datetime('now'), datetime('now'))`,
	} {
		t.Run(ime, func(t *testing.T) {
			u, _ := cvor(t)
			postavi(t, u, kvar)
			stari := []arhiva.KvarPrograma{redakBiljeske("proba", IzvorRucnog, zg(2026, 11, 1, 7), napomenaBiljeske+"procjena")}
			if got, err := u.retciBiljeski(stari); err == nil || len(got) != 1 {
				t.Errorf("retci %v, greška %v", got, err)
			}
		})
	}
}
