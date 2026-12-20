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
// letve proba i njegovog niza kvara, kao „dan sat:minuta=vrijednost” u UTC;
// vrijeme izvan pune minute dobije i sekunde.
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
		v, err := stupac(a, `SELECT strftime('%d %H:%M', o.vrijeme, 'unixepoch')
				|| CASE WHEN o.vrijeme % 60 <> 0 THEN strftime(':%S', o.vrijeme, 'unixepoch') ELSE '' END
				|| '=' || CAST(o.vrijednost AS INTEGER)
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
// ispravljena vrijednost ostaje u ručnom nizu. Vrijedi i kad pospremanje
// ispravljeno očitanje obriše: svježa je njegovu vrijednost upisala, pa
// stara bilješka ne oživi (drugi pregled #1123).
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

	postavi(t, u, `DELETE FROM readings WHERE id = 'r1'`) // pospremanje: uloženo i starije od 13 dana
	noc(t, u, zg(2026, 12, 10, 1))
	if g := izdvojeni(t, koren, kad); len(g) != 0 {
		t.Errorf("pospremljeno ispravljeno izdvojeno je pod %v", g)
	}
	if a := rucniUArhivi(t, koren); !slices.Equal(a[IzvorRucnog], []string{"24 06:00=205"}) || len(a[arhiva.Kvarni(IzvorRucnog)]) != 0 {
		t.Errorf("arhiva nakon pospremanja: %v", a)
	}
}

// Pouzdano i procjena iz iste sekunde, pouzdano upisano zadnje: u arhivi je
// pouzdano. Pospremanje ga poslije obriše, a procjena ostaje u bazi
// zauvijek. Svježa je u taj trenutak upisala vrijednost pouzdanog, pa
// procjena ne izdvaja ono što je od pouzdanog ostalo u arhivi (drugi
// pregled #1123).
func TestRucnoIstaSekundaPospremljenoPouzdanoOstaje(t *testing.T) {
	u, koren := cvor(t)
	kad := zg(2026, 11, 24, 7)
	upisi(t, u, "proba", javnivodostaji.Podrijetlo, zg(2026, 11, 24, 10), 210, nil, nil, "")
	rucno(t, u, "objekt", kad, 200, "", "")
	rucno(t, u, "izravno", kad, 205, "", "")
	postavi(t, u, `UPDATE readings SET vrsta_biljeske = ? WHERE id = 'objekt'`, models.BiljeskaProcjena)
	postavi(t, u, `UPDATE readings SET updated_at = datetime('now', '+1 minute') WHERE id = 'izravno'`)
	noc(t, u, zg(2026, 11, 25, 1))
	postavi(t, u, `DELETE FROM readings WHERE id = 'izravno'`) // pospremanje: uloženo i starije od 13 dana
	noc(t, u, zg(2026, 12, 10, 1))
	if g := izdvojeni(t, koren, kad); len(g) != 0 {
		t.Errorf("izdvojeno pod %v", g)
	}
	if a := rucniUArhivi(t, koren); !slices.Equal(a[IzvorRucnog], []string{"24 06:00=205"}) || len(a[arhiva.Kvarni(IzvorRucnog)]) != 0 {
		t.Errorf("arhiva nakon pospremanja: %v", a)
	}
}

// Pouzdano očitanje koje je svježa upisala, a operater ga u zadnjih 12
// dana ispravi u procjenu s drugim vodostajem ili ga obriše dok je u istoj
// sekundi procjena, ide u kvar: razlika prema popisu upisanih ondje ne može
// doći od pospremanja. Izdvojeno ostaje izdvojeno i kad trenutak postane
// stariji od 12 dana (drugi pregled #1123).
func TestRucnoIspravljenoPouzdanoIdeUKvar(t *testing.T) {
	kad := zg(2026, 11, 24, 7)
	for ime, ispravi := range map[string]func(*testing.T, *Ulagac){
		"pouzdano postalo procjena s drugim vodostajem": func(t *testing.T, u *Ulagac) {
			postavi(t, u, `UPDATE readings SET vrsta_biljeske = ?, level_cm = 210 WHERE id = 'izravno'`, models.BiljeskaProcjena)
		},
		"obrisano pouzdano uz procjenu iz iste sekunde": func(t *testing.T, u *Ulagac) {
			postavi(t, u, `DELETE FROM readings WHERE id = 'izravno'`)
		},
	} {
		t.Run(ime, func(t *testing.T) {
			u, koren := cvor(t)
			upisi(t, u, "proba", javnivodostaji.Podrijetlo, zg(2026, 11, 24, 10), 210, nil, nil, "")
			rucno(t, u, "objekt", kad, 200, "", "")
			rucno(t, u, "izravno", kad, 205, "", "")
			postavi(t, u, `UPDATE readings SET vrsta_biljeske = ? WHERE id = 'objekt'`, models.BiljeskaProcjena)
			postavi(t, u, `UPDATE readings SET updated_at = datetime('now', '+1 minute') WHERE id = 'izravno'`)
			noc(t, u, zg(2026, 11, 25, 1))
			ispravi(t, u)
			for _, sada := range []time.Time{zg(2026, 11, 26, 1), zg(2026, 12, 10, 1)} {
				noc(t, u, sada)
				if g := izdvojeni(t, koren, kad); !slices.Equal(g, []string{IzvorRucnog}) {
					t.Errorf("%v: izdvojeno pod %v", sada, g)
				}
				if a := rucniUArhivi(t, koren); len(a[IzvorRucnog]) != 0 || !slices.Equal(a[arhiva.Kvarni(IzvorRucnog)], []string{"24 06:00=205"}) {
					t.Errorf("%v: arhiva %v", sada, a)
				}
			}
		})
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

// Redak drži minutu, a gradnja njime izdvaja samo vrijednost iz pune
// minute. Procjena iz pune minute koja je u stablu (uložena dok je bila
// pouzdana) ide u kvar i kad je pola minute poslije pouzdano, a ono ostaje
// u arhivi, i kad ga pospremanje obriše. Procjena iz pola minute ne daje
// redak, jer bi izdvojila pouzdano iz pune minute (drugi pregled #1123).
func TestRucnoProcjenaIPouzdanoIstaMinutaDrugaSekunda(t *testing.T) {
	kad := zg(2026, 11, 24, 7)
	for _, sl := range []struct {
		ime         string
		procjena    time.Duration
		izdvojeno   []string
		ruc, uKvaru []string
	}{
		{"procjena u punoj minuti", 0, []string{IzvorRucnog}, []string{"24 06:00:30=205"}, []string{"24 06:00=200"}},
		{"procjena u pola minute", 30 * time.Second, nil, []string{"24 06:00=205", "24 06:00:30=200"}, nil},
	} {
		t.Run(sl.ime, func(t *testing.T) {
			u, koren := cvor(t)
			upisi(t, u, "proba", javnivodostaji.Podrijetlo, zg(2026, 11, 24, 10), 210, nil, nil, "")
			rucno(t, u, "procjena", kad.Add(sl.procjena), 200, "", "")
			rucno(t, u, "pouzdano", kad.Add(30*time.Second-sl.procjena), 205, "", "")
			noc(t, u, zg(2026, 11, 25, 1))
			postavi(t, u, `UPDATE readings SET vrsta_biljeske = ? WHERE id = 'procjena'`, models.BiljeskaProcjena)
			noc(t, u, zg(2026, 11, 26, 1))
			if g := izdvojeni(t, koren, kad); !slices.Equal(g, sl.izdvojeno) {
				t.Errorf("izdvojeno pod %v, želim %v", g, sl.izdvojeno)
			}
			a := rucniUArhivi(t, koren)
			if !slices.Equal(a[IzvorRucnog], sl.ruc) || !slices.Equal(a[arhiva.Kvarni(IzvorRucnog)], sl.uKvaru) {
				t.Errorf("arhiva %v, želim ručni %v i kvar %v", a, sl.ruc, sl.uKvaru)
			}
			postavi(t, u, `DELETE FROM readings WHERE id = 'pouzdano'`) // pospremanje: uloženo i starije od 13 dana
			noc(t, u, zg(2026, 12, 12, 1))
			if a := rucniUArhivi(t, koren); !slices.Equal(a[IzvorRucnog], sl.ruc) {
				t.Errorf("nakon pospremanja pouzdanog ručni niz je %v, želim %v", a[IzvorRucnog], sl.ruc)
			}
		})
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
	got, err := u.retciBiljeski(zg(2026, 12, 1, 1), stari)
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
			if got, err := u.retciBiljeski(zg(2026, 12, 1, 1), stari); err == nil || len(got) != 1 {
				t.Errorf("retci %v, greška %v", got, err)
			}
		})
	}
}
