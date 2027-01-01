package arhiva

import (
	"bytes"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// izveziPaketLetve izdaje paket zadane letve s nastankom minutu ranije, da
// kasnija gradnja na primatelju u istoj sekundi ne zadrži isti trenutak osvježenja.
func izveziPaketLetve(t *testing.T, r *racunaloProbe, letva string, izdanje int) *Sadrzaj {
	t.Helper()
	var b bytes.Buffer
	if _, err := Izvezi(r.db, letva, izdanje, r.ime, &b); err != nil {
		t.Fatal(err)
	}
	s, err := Procitaj(bytes.NewReader(b.Bytes()), int64(b.Len()))
	if err != nil {
		t.Fatal(err)
	}
	s.Manifest.Nastalo = s.Manifest.Nastalo.Add(-time.Minute)
	return s
}

// upisiSatne upisuje satni vodostaj zadanog izvora i letve u stablo računala.
func upisiSatne(t *testing.T, r *racunaloProbe, sliv, letva, izvor string, od, do int, bez ...int) string {
	t.Helper()
	var redci []Redak
	for _, z := range satni(od, do, bez...) {
		redci = append(redci, Redak{Vrijeme: time.Unix(z.t, 0).UTC(), Vrijednost: z.v})
	}
	put, err := Upisi(r.koren, sliv, letva, izvor, "vodostaj", "satni", redci)
	if err != nil {
		t.Fatal(err)
	}
	return put
}

// javljacProbe bilježi pozive Korak kako bi se provjerilo prosljeđivanje
// napretka pri IzgradiUzZamjenu.
type javljacProbe struct {
	bytes.Buffer
	koraci int
}

// Korak broji primljene korake gradnje.
func (j *javljacProbe) Korak(string, int, int) { j.koraci++ }

// Gradnja letve sa starim datotekama ne smije obrisati novija očitanja koja su
// stigla paketom: letva se ne slaže iznova, arhiva, spoj i krivulje ostaju
// netaknuti, a greška je GreskaGubitka s jasnim objašnjenjem.
func TestGradnjaNeVracaPrimljenuLetvuUnatrag(t *testing.T) {
	izdavac := novoRacunalo(t, "izdavac")
	upisiSatne(t, izdavac, "sutla", "zelengrad", "cop", 0, 19)
	if _, err := Izgradi(izdavac.koren, izdavac.baza, "zelengrad", nil); err != nil {
		t.Fatal(err)
	}

	primatelj := novoRacunalo(t, "primatelj")
	if err := Ugradi(primatelj.db, primatelj.baza, izveziPaketLetve(t, izdavac, "zelengrad", 1)); err != nil {
		t.Fatal(err)
	}

	// Na primatelju u stablu stoji starija datoteka sa samo prvih 10 sati,
	// a netko pritom uveze i novu krivulju protoka.
	upisiSatne(t, primatelj, "sutla", "zelengrad", "cop", 0, 9)
	putK := putKrivulja(primatelj.koren, "sutla", "zelengrad")
	zapisiDatoteku(t, putK, "vrijedi_od;vrijedi_do;od_cm;do_cm;oblik;p1;p2;p3;p4;izvor;napomena\n"+
		"2026-01-01;;-100;500;polinom;1;2;3;;DHMZ;\n")

	_, err := Izgradi(primatelj.koren, primatelj.baza, "zelengrad", nil)
	var gg GreskaGubitka
	if !errors.As(err, &gg) || gg.Gubitak.Ocitanja != 10 {
		t.Fatalf("očekivana GreskaGubitka za 10 očitanja, dobiveno: %v", err)
	}
	for _, dio := range []string{"zelengrad", "10 očitanja", "primljenog paketa"} {
		if !strings.Contains(err.Error(), dio) {
			t.Errorf("poruka greške nema %q: %q", dio, err.Error())
		}
	}
	if n := broj(t, primatelj.db, `SELECT count(*) FROM ocitanja`); n != 20 {
		t.Errorf("nakon odbijene gradnje u arhivi ostalo %d očitanja, a treba 20", n)
	}
	if n := broj(t, primatelj.db, `SELECT count(*) FROM spoj WHERE letva = 'zelengrad' AND korak = 'satni'`); n != 20 {
		t.Errorf("nakon odbijene gradnje u spoju ostalo %d satnih vrijednosti, a treba 20", n)
	}
	if n := broj(t, primatelj.db, `SELECT count(*) FROM hq_krivulje WHERE letva = 'zelengrad'`); n != 0 {
		t.Errorf("odbijena gradnja upisala je %d krivulja", n)
	}
	if err := os.Remove(putK); err != nil {
		t.Fatal(err)
	}
	// Kad se datoteka dopuni svime što paket ima i novijim satima, gradnja prolazi.
	upisiSatne(t, primatelj, "sutla", "zelengrad", "cop", 0, 24)
	if _, err := Izgradi(primatelj.koren, primatelj.baza, "zelengrad", nil); err != nil {
		t.Fatalf("gradnja s dopunjenim datotekama pala: %v", err)
	}
	if n := broj(t, primatelj.db, `SELECT count(*) FROM ocitanja`); n != 25 {
		t.Errorf("nakon dopunjene gradnje ima %d očitanja, očekivano 25", n)
	}
}

// Izričita zamjena (IzgradiUzZamjenu) dopušta skraćivanje samo izričito
// zamijenjenog niza; ostali primljeni nizovi iste letve ostaju zaštićeni.
func TestGradnjaDopustaIzricituZamjenuIStitiOstale(t *testing.T) {
	izdavac := novoRacunalo(t, "izdavac")
	upisiSatne(t, izdavac, "sutla", "kamengrad", "cop", 0, 19)
	upisiSatne(t, izdavac, "sutla", "kamengrad", "hv-uzivo", 0, 19)
	if _, err := Izgradi(izdavac.koren, izdavac.baza, "kamengrad", nil); err != nil {
		t.Fatal(err)
	}

	primatelj := novoRacunalo(t, "primatelj")
	if err := Ugradi(primatelj.db, primatelj.baza, izveziPaketLetve(t, izdavac, "kamengrad", 1)); err != nil {
		t.Fatal(err)
	}

	// Oba niza imaju starije lokalne datoteke: izričita zamjena za cop i
	// dalje mora stati zbog zastarjelog hv-uzivo.
	upisiSatne(t, primatelj, "sutla", "kamengrad", "cop", 0, 4)
	putHV := upisiSatne(t, primatelj, "sutla", "kamengrad", "hv-uzivo", 0, 4)
	zamjenaCop := ZamjenaNiza{Letva: "kamengrad", Izvor: "cop", Velicina: "vodostaj", Vrsta: "satni"}

	_, err := IzgradiUzZamjenu(primatelj.koren, primatelj.baza, "kamengrad", nil, zamjenaCop)
	var gg GreskaGubitka
	if !errors.As(err, &gg) || gg.Gubitak.Ocitanja != 15 {
		t.Fatalf("očekivana GreskaGubitka za 15 očitanja hv-uzivo, dobiveno: %v", err)
	}

	// Bez izričite zamjene IzgradiUzZamjenu ponaša se jednako kao Izgradi.
	if _, err := IzgradiUzZamjenu(primatelj.koren, primatelj.baza, "kamengrad", nil); !errors.As(err, &gg) {
		t.Fatalf("IzgradiUzZamjenu bez zamjena mora odbiti gubitak, dobiveno: %v", err)
	}

	// Kad zastarjela datoteka drugog niza nestane, izričita zamjena za cop prolazi,
	// a hv-uzivo iz paketa ostaje netaknut s 20 očitanja.
	if err := os.Remove(putHV); err != nil {
		t.Fatal(err)
	}
	jp := &javljacProbe{}
	if _, err := IzgradiUzZamjenu(primatelj.koren, primatelj.baza, "kamengrad", jp, zamjenaCop); err != nil {
		t.Fatalf("izričita zamjena cop pala: %v", err)
	}
	if jp.koraci == 0 {
		t.Error("IzgradiUzZamjenu nije proslijedio nijedan korak")
	}
	if n := broj(t, primatelj.db, `SELECT count(*) FROM ocitanja o JOIN nizovi n ON n.id = o.niz WHERE n.letva = 'kamengrad' AND n.izvor = 'cop'`); n != 5 {
		t.Errorf("cop nakon zamjene ima %d očitanja, očekivano 5", n)
	}
	if n := broj(t, primatelj.db, `SELECT count(*) FROM ocitanja o JOIN nizovi n ON n.id = o.niz WHERE n.letva = 'kamengrad' AND n.izvor = 'hv-uzivo'`); n != 20 {
		t.Errorf("hv-uzivo iz paketa ima %d očitanja, očekivano 20", n)
	}
}

// Rubni slučajevi: lokalni niz bez paketa, novi niz uz primljenu letvu,
// dopuštena rupa do NajviseZaredom, izdvajanje i vraćanje kvarova te niz koji
// ostaje netaknut u arhivi.
func TestGradnjaPrimljeneLetveRubovi(t *testing.T) {
	t.Run("lokalni niz bez paketa i novi izvor uz primljenu letvu", func(t *testing.T) {
		izdavac := novoRacunalo(t, "izdavac")
		upisiSatne(t, izdavac, "sutla", "bistrica", "cop", 0, 19)
		if _, err := Izgradi(izdavac.koren, izdavac.baza, "bistrica", nil); err != nil {
			t.Fatal(err)
		}
		primatelj := novoRacunalo(t, "primatelj")
		if err := Ugradi(primatelj.db, primatelj.baza, izveziPaketLetve(t, izdavac, "bistrica", 1)); err != nil {
			t.Fatal(err)
		}
		// Dodavanje novog izvora (rhmz) bez lokalne datoteke za cop prolazi.
		upisiSatne(t, primatelj, "sutla", "bistrica", "rhmz", 0, 4)
		if _, err := Izgradi(primatelj.koren, primatelj.baza, "bistrica", nil); err != nil {
			t.Fatalf("novi izvor uz primljenu letvu pao: %v", err)
		}
		// Skraćivanje vlastitog (neprimljenog) niza rhmz prolazi kao i prije.
		upisiSatne(t, primatelj, "sutla", "bistrica", "rhmz", 0, 1)
		if _, err := Izgradi(primatelj.koren, primatelj.baza, "bistrica", nil); err != nil {
			t.Fatalf("skraćivanje lokalnog niza palo: %v", err)
		}
		if n := broj(t, primatelj.db, `SELECT count(*) FROM ocitanja o JOIN nizovi n ON n.id = o.niz WHERE n.izvor = 'cop'`); n != 20 {
			t.Errorf("primljeni cop ima %d očitanja, očekivano 20", n)
		}
	})

	t.Run("rupa do NajviseZaredom prolazi a dulja ne", func(t *testing.T) {
		izdavac := novoRacunalo(t, "izdavac")
		upisiSatne(t, izdavac, "sutla", "trnovec", "cop", 0, 19)
		if _, err := Izgradi(izdavac.koren, izdavac.baza, "trnovec", nil); err != nil {
			t.Fatal(err)
		}
		primatelj := novoRacunalo(t, "primatelj")
		if err := Ugradi(primatelj.db, primatelj.baza, izveziPaketLetve(t, izdavac, "trnovec", 1)); err != nil {
			t.Fatal(err)
		}
		// Tri zaredom nedostaju -> odbija se.
		upisiSatne(t, primatelj, "sutla", "trnovec", "cop", 0, 19, 5, 6, 7)
		var gg GreskaGubitka
		if _, err := Izgradi(primatelj.koren, primatelj.baza, "trnovec", nil); !errors.As(err, &gg) || gg.Gubitak.Ocitanja != 3 {
			t.Fatalf("očekivana GreskaGubitka za 3 očitanja, dobiveno: %v", err)
		}
		// Dva zaredom nedostaju (NajviseZaredom) -> prolazi.
		upisiSatne(t, primatelj, "sutla", "trnovec", "cop", 0, 19, 5, 6)
		if _, err := Izgradi(primatelj.koren, primatelj.baza, "trnovec", nil); err != nil {
			t.Fatalf("dva nedostajuća očitanja pala: %v", err)
		}
	})

	t.Run("odvajanje kvarova i nepromijenjeni dio skupine", func(t *testing.T) {
		izdavac := novoRacunalo(t, "izdavac")
		upisiSatne(t, izdavac, "sutla", "dubrava", "cop", 0, 19)
		upisiSatne(t, izdavac, "sutla", "dubrava", "cop"+NastavakIspravljeno, 0, 5)
		odKvar := sat(5).In(Zagreb).Format("2006-01-02 15:04")
		doKvar := sat(9).In(Zagreb).Format("2006-01-02 15:04")
		kvarSadrzaj := "letva;izvor;velicina;od;do;najmanje;najvise;napomena\n" +
			"dubrava;cop;vodostaj;" + odKvar + ";" + doKvar + ";;;pokus\n"
		zapisiDatoteku(t, filepath.Join(izdavac.koren, datotekaKvarova), kvarSadrzaj)
		if _, err := Izgradi(izdavac.koren, izdavac.baza, "dubrava", nil); err != nil {
			t.Fatal(err)
		}

		// Primatelj ima samo lokalnu datoteku cop-kvar (bez cop): cop ostaje
		// netaknut u arhivi, pa cjelovit cop-kvar prolazi, a skraćeni ne.
		primatelj := novoRacunalo(t, "primatelj")
		if err := Ugradi(primatelj.db, primatelj.baza, izveziPaketLetve(t, izdavac, "dubrava", 1)); err != nil {
			t.Fatal(err)
		}
		upisiSatne(t, primatelj, "sutla", "dubrava", Kvarni("cop"), 5, 6)
		var gg GreskaGubitka
		if _, err := Izgradi(primatelj.koren, primatelj.baza, "dubrava", nil); !errors.As(err, &gg) || gg.Gubitak.Ocitanja != 3 {
			t.Fatalf("skraćeni cop-kvar morao je pasti s 3 očitanja, dobiveno: %v", err)
		}
		upisiSatne(t, primatelj, "sutla", "dubrava", Kvarni("cop"), 5, 9)
		if _, err := Izgradi(primatelj.koren, primatelj.baza, "dubrava", nil); err != nil {
			t.Fatalf("potpuni cop-kvar uz netaknuti cop pao: %v", err)
		}

		// Primatelj 2: ima cjelovit cop i isti kvarovi.csv (odvaja u cop-kvar),
		// a zatim prazni kvarovi.csv (vraća iz cop-kvar u cop) — nijedno nije gubitak.
		prim2 := novoRacunalo(t, "prim2")
		if err := Ugradi(prim2.db, prim2.baza, izveziPaketLetve(t, izdavac, "dubrava", 1)); err != nil {
			t.Fatal(err)
		}
		upisiSatne(t, prim2, "sutla", "dubrava", "cop", 0, 19)
		zapisiDatoteku(t, filepath.Join(prim2.koren, datotekaKvarova), kvarSadrzaj)
		if _, err := Izgradi(prim2.koren, prim2.baza, "dubrava", nil); err != nil {
			t.Fatalf("odvajanje kvarova palo: %v", err)
		}
		// Ponovno primanje pa vraćanje kvarova bez kvarovi.csv (cop-kvar prazan).
		if err := Ugradi(prim2.db, prim2.baza, izveziPaketLetve(t, izdavac, "dubrava", 2)); err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(filepath.Join(prim2.koren, datotekaKvarova)); err != nil {
			t.Fatal(err)
		}
		if _, err := Izgradi(prim2.koren, prim2.baza, "dubrava", nil); err != nil {
			t.Fatalf("vraćanje kvarova bez kvarovi.csv palo: %v", err)
		}
	})
}

// Kvarovi čitanja baze i oštećena datoteka u stablu pri provjeri gubitka
// vraćaju grešku i ne brišu arhivu.
func TestProvjeraGubitkaGradnjeGreske(t *testing.T) {
	izdavac := novoRacunalo(t, "izdavac")
	upisiSatne(t, izdavac, "sutla", "lipik", "cop", 0, 9)
	if _, err := Izgradi(izdavac.koren, izdavac.baza, "lipik", nil); err != nil {
		t.Fatal(err)
	}
	primatelj := novoRacunalo(t, "primatelj")
	if err := Ugradi(primatelj.db, primatelj.baza, izveziPaketLetve(t, izdavac, "lipik", 1)); err != nil {
		t.Fatal(err)
	}
	put := upisiSatne(t, primatelj, "sutla", "lipik", "cop", 0, 9)
	nizovi, err := popisi(primatelj.koren, "lipik")
	if err != nil {
		t.Fatal(err)
	}
	const nema = "SELECT 1 FROM nema_takve_tablice"
	for _, s := range []struct {
		ime    string
		uzorak string
		zamj   string
	}{
		{"upit primljenih skupina", "SELECT DISTINCT izvor", nema},
		{"čitanje primljenih skupina", "SELECT DISTINCT izvor", "SELECT NULL, NULL, NULL"},
		{"upit vremena primljenih", "JOIN ocitanja o", nema},
		{"čitanje vremena primljenih", "JOIN ocitanja o", "SELECT NULL, NULL, NULL, NULL"},
	} {
		t.Run(s.ime, func(t *testing.T) {
			if _, err := provjeriGubitakGradnje(upitSKvarom{primatelj.db, s.uzorak, s.zamj}, "", nizovi, nil, nil, io.Discard); err == nil {
				t.Errorf("%s: očekivana greška, dobiveno nil", s.ime)
			}
		})
	}

	// Nečitljiva lokalna datoteka javlja grešku pri provjeri gubitka.
	if err := os.WriteFile(put, []byte("vrijeme_utc;vodostaj_cm\nlos-datum;100\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Izgradi(primatelj.koren, primatelj.baza, "lipik", nil); err == nil {
		t.Error("očekivana greška za nečitljivu lokalnu datoteku")
	}

	// Prazan popis nizova u pripremiGradnjuNizova vraća nil bez greške.
	if kv, pr, err := pripremiGradnjuNizova(primatelj.db, primatelj.koren, "", map[string]*niz{}, nil, nil, io.Discard); err != nil || kv != nil || len(pr.imena) != 0 {
		t.Errorf("prazni nizovi: kv=%v pr=%+v err=%v", kv, pr, err)
	}

	// Pokvareni kvarovi.csv vraća grešku iz pripremiGradnjuNizova.
	zapisiDatoteku(t, filepath.Join(primatelj.koren, datotekaKvarova), "letva;izvor;velicina;od;do\nlos\n")
	if _, _, err := pripremiGradnjuNizova(primatelj.db, primatelj.koren, "lipik", nizovi, nil, nil, io.Discard); err == nil {
		t.Error("pokvareni kvarovi.csv morao je vratiti grešku")
	}

	// Prazan popis nizova u provjeriGubitkaGradnje prolazi bez greške.
	var db *sql.DB = primatelj.db
	if _, err := provjeriGubitakGradnje(db, "", map[string]*niz{}, nil, nil, io.Discard); err != nil {
		t.Errorf("prazni nizovi u provjeriGubitkaGradnje: %v", err)
	}

	// Greška čitanja tablice izvora prekida Izgradi prije gradnje nizova.
	losPut := filepath.Join(t.TempDir(), "losa-arhiva.db")
	losDB, err := sql.Open("sqlite", AdresaZaPisanje(losPut))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := losDB.Exec(`CREATE TABLE izvori (naziv TEXT PRIMARY KEY, tocnost INTEGER, red INTEGER, ukljucen INTEGER, mapa TEXT, napomena TEXT);
		INSERT INTO izvori VALUES ('pokvaren', 1, 1, 1, '', NULL);`); err != nil {
		t.Fatal(err)
	}
	if err := losDB.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := Izgradi(primatelj.koren, losPut, "lipik", nil); err == nil {
		t.Error("Izgradi nad nečitljivom tablicom izvora morao je vratiti grešku")
	}
}

// Pri gradnji cijele arhive (samo == "") letva sa starim datotekama ne smije
// zaustaviti ostale: takva se letva preskoči i ostane u arhivi netaknuta
// (nizovi, spoj, krivulje, profili, promjene kote i sirotani), ostale se
// slože, a na kraju se vrati greška s popisom preskočenih letvi.
func TestPunaGradnjaPreskaceSamoStareLetve(t *testing.T) {
	izdavac := novoRacunalo(t, "izdavac")
	upisiSatne(t, izdavac, "sutla", "alfa", "cop", 0, 19)
	if _, err := Izgradi(izdavac.koren, izdavac.baza, "alfa", nil); err != nil {
		t.Fatal(err)
	}

	primatelj := novoRacunalo(t, "primatelj")
	if err := Ugradi(primatelj.db, primatelj.baza, izveziPaketLetve(t, izdavac, "alfa", 1)); err != nil {
		t.Fatal(err)
	}

	// Za alfu u stablu stoje starije datoteke plus nova krivulja, profil i
	// promjena kote; za betu uredni lokalni podaci, krivulja, profil i promjena kote.
	upisiSatne(t, primatelj, "sutla", "alfa", "cop", 0, 4)
	upisiSatne(t, primatelj, "sutla", "beta", "cop", 0, 14)
	krivuljaCSV := "vrijedi_od;vrijedi_do;od_cm;do_cm;oblik;p1;p2;p3;p4;izvor;napomena\n2026-01-01;;-100;500;polinom;1;2;3;;DHMZ;\n"
	zapisiDatoteku(t, putKrivulja(primatelj.koren, "sutla", "alfa"), krivuljaCSV)
	zapisiDatoteku(t, putKrivulja(primatelj.koren, "sutla", "beta"), krivuljaCSV)
	profilCSV := "# poprečni profil korita, mjereno 2026-02-01, vodostaj pri mjerenju 120 cm, kota nule 80.50 HVRS71\nstacionaza;visina\n0;85\n10;79\n"
	zapisiDatoteku(t, putProfila(primatelj.koren, "sutla", "alfa", "2026-02-01"), profilCSV)
	zapisiDatoteku(t, putProfila(primatelj.koren, "sutla", "beta", "2026-02-01"), profilCSV)
	zapisiDatoteku(t, filepath.Join(primatelj.koren, "promjene-kote.csv"),
		"letva;datum;pomak_cm;izvor;napomena\nalfa;1960-01-01;10;el;stara\nbeta;1965-01-01;15;el;nova\n")
	// U arhivi su i sirotan profil za alfu te sirotan niz za betu, da se
	// provjeri da preskočena alfa ne ulazi u Sirotani, a beta ulazi.
	if _, err := primatelj.db.Exec(`INSERT INTO profili (letva, datum, vodostaj, kota_nule, pomak_m, crtaj, sustav_kote)
		VALUES ('alfa', '2020-05-01', 100, 80, 0, 1, 'HVRS71')`); err != nil {
		t.Fatal(err)
	}
	if _, err := primatelj.db.Exec(`INSERT INTO nizovi (sliv, letva, izvor, velicina, vrsta, osvjezeno)
		VALUES ('sutla', 'beta', 'rhmz', 'vodostaj', 'satni', '2026-01-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}

	var dnevnik bytes.Buffer
	iz, err := Izgradi(primatelj.koren, primatelj.baza, "", &dnevnik)
	var gg GreskaGubitka
	if !errors.As(err, &gg) || gg.Gubitak.Ocitanja != 15 {
		t.Fatalf("očekivana GreskaGubitka za 15 očitanja alfe, dobiveno: %v", err)
	}
	if !strings.Contains(err.Error(), "preskočena je 1 letva") || !strings.Contains(err.Error(), "alfa") || strings.Contains(err.Error(), "beta") {
		t.Errorf("neočekivana poruka greške: %q", err.Error())
	}
	if !strings.Contains(dnevnik.String(), "preskačem letvu alfa") {
		t.Errorf("dnevnik nema napomenu o preskoku alfe: %q", dnevnik.String())
	}
	if iz.Nizova != 1 {
		t.Errorf("izgrađeno %d nizova, očekivano 1 (samo beta)", iz.Nizova)
	}
	// Beta je cijela izgrađena.
	if n := broj(t, primatelj.db, `SELECT count(*) FROM ocitanja o JOIN nizovi n ON n.id = o.niz WHERE n.letva = 'beta'`); n != 15 {
		t.Errorf("beta ima %d očitanja, očekivano 15", n)
	}
	if n := broj(t, primatelj.db, `SELECT count(*) FROM spoj WHERE letva = 'beta' AND korak = 'satni'`); n != 15 {
		t.Errorf("beta u spoju ima %d sati, očekivano 15", n)
	}
	if n := broj(t, primatelj.db, `SELECT count(*) FROM hq_krivulje WHERE letva = 'beta'`); n != 1 {
		t.Errorf("beta ima %d krivulja, očekivano 1", n)
	}
	if n := broj(t, primatelj.db, `SELECT count(*) FROM profili WHERE letva = 'beta'`); n != 1 {
		t.Errorf("beta ima %d profila, očekivano 1", n)
	}
	if n := broj(t, primatelj.db, `SELECT count(*) FROM promjene_kote WHERE letva = 'beta'`); n != 1 {
		t.Errorf("beta ima %d promjena kote, očekivano 1", n)
	}
	// Alfa je potpuno netaknuta.
	if n := broj(t, primatelj.db, `SELECT count(*) FROM ocitanja o JOIN nizovi n ON n.id = o.niz WHERE n.letva = 'alfa'`); n != 20 {
		t.Errorf("alfa ima %d očitanja, očekivano 20", n)
	}
	if n := broj(t, primatelj.db, `SELECT count(*) FROM spoj WHERE letva = 'alfa' AND korak = 'satni'`); n != 20 {
		t.Errorf("alfa u spoju ima %d sati, očekivano 20", n)
	}
	if n := broj(t, primatelj.db, `SELECT count(*) FROM hq_krivulje WHERE letva = 'alfa'`); n != 0 {
		t.Errorf("preskočena alfa dobila je %d krivulja", n)
	}
	if n := broj(t, primatelj.db, `SELECT count(*) FROM profili WHERE letva = 'alfa'`); n != 1 {
		t.Errorf("preskočena alfa ima %d profila, očekivano samo zatečeni 1", n)
	}
	if n := broj(t, primatelj.db, `SELECT count(*) FROM promjene_kote WHERE letva = 'alfa'`); n != 0 {
		t.Errorf("preskočena alfa dobila je %d promjena kote", n)
	}
	for _, s := range iz.Sirotani {
		if s.Letva == "alfa" {
			t.Errorf("preskočena alfa završila je u sirotanima: %+v", s)
		}
	}
	if len(iz.Sirotani) != 1 || iz.Sirotani[0].Letva != "beta" {
		t.Errorf("sirotani bete: %+v", iz.Sirotani)
	}
}

// Kad je preskočeno više od pet letvi, poruka nabraja prvih pet po abecedi
// pa „i još N”; kad su preskočene sve letve u stablu, vraća se ta greška, a
// ne greška da u stablu nema nizova.
func TestPunaGradnjaNabrajNajvisePetPreskocenih(t *testing.T) {
	izdavac := novoRacunalo(t, "izdavac")
	primatelj := novoRacunalo(t, "primatelj")
	stare := []string{"letva-a", "letva-b", "letva-c", "letva-d", "letva-e", "letva-f", "letva-g"}
	for i, letva := range stare {
		// Različiti rasponi da preskoceneGradnje.dodaj pokrije širenje i na Od i na Do.
		od := 10 - i
		upisiSatne(t, izdavac, "sutla", letva, "cop", od, od+15)
		if _, err := Izgradi(izdavac.koren, izdavac.baza, letva, nil); err != nil {
			t.Fatal(err)
		}
		if err := Ugradi(primatelj.db, primatelj.baza, izveziPaketLetve(t, izdavac, letva, 1)); err != nil {
			t.Fatal(err)
		}
		upisiSatne(t, primatelj, "sutla", letva, "cop", od, od+3)
	}
	putZ := upisiSatne(t, primatelj, "sutla", "letva-z", "cop", 0, 9)

	iz, err := Izgradi(primatelj.koren, primatelj.baza, "", nil)
	if err == nil {
		t.Fatal("očekivana greška za sedam preskočenih letvi")
	}
	zelim := fmt.Sprintf("preskočeno je 7 letvi sa starijim datotekama od primljenog paketa: %s i još 2",
		"letva-a, letva-b, letva-c, letva-d, letva-e")
	if !strings.Contains(err.Error(), zelim) {
		t.Errorf("poruka greške:\n  dobiveno: %s\n  očekivano da sadrži: %s", err.Error(), zelim)
	}
	if iz.Nizova != 1 {
		t.Errorf("očekivano da se izgradi 1 uredna letva (letva-z), dobiveno %d", iz.Nizova)
	}
	if n := broj(t, primatelj.db, `SELECT count(*) FROM ocitanja o JOIN nizovi n ON n.id = o.niz WHERE n.letva = 'letva-z'`); n != 10 {
		t.Errorf("letva-z ima %d očitanja, očekivano 10", n)
	}

	// Kad uklonimo jedinu urednu letvu, sve su preskočene: greška mora ostati
	// popis preskočenih, ne „u stablu nema nijednog niza”.
	if err := os.Remove(putZ); err != nil {
		t.Fatal(err)
	}
	_, err = Izgradi(primatelj.koren, primatelj.baza, "", nil)
	if err == nil || !strings.Contains(err.Error(), zelim) {
		t.Errorf("kad su sve letve preskočene, dobiveno: %v", err)
	}
}
