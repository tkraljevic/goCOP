package arhiva

import (
	"bytes"
	"database/sql"
	"fmt"
	"path/filepath"
	"slices"
	"testing"
)

// Sve letve, slivovi i brojevi u ovim provjerama su izmišljeni.

// nizVrijednosti vraća vrijednosti niza letve iz baze kao „sat=vrijednost”.
func nizVrijednosti(t *testing.T, db *sql.DB, letva, izvor, velicina string) []string {
	t.Helper()
	rows, err := db.Query(`SELECT strftime('%H', o.vrijeme, 'unixepoch'), o.vrijednost
		FROM ocitanja o JOIN nizovi n ON n.id = o.niz
		WHERE n.letva = ? AND n.izvor = ? AND n.velicina = ? ORDER BY o.vrijeme`, letva, izvor, velicina)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var sat string
		var v float64
		if err := rows.Scan(&sat, &v); err != nil {
			t.Fatal(err)
		}
		out = append(out, fmt.Sprintf("%s=%g", sat, v))
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

// spojProtoka vraća satne protoke letve iz spoja kao „sat=vrijednost izvor”.
func spojProtoka(t *testing.T, db *sql.DB, letva string) []string {
	t.Helper()
	rows, err := db.Query(`SELECT strftime('%H', vrijeme, 'unixepoch'), vrijednost, izvor
		FROM spoj WHERE letva = ? AND velicina = 'protok' AND korak = 'satni' ORDER BY vrijeme`, letva)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var sat, izvor string
		var v float64
		if err := rows.Scan(&sat, &v, &izvor); err != nil {
			t.Fatal(err)
		}
		out = append(out, fmt.Sprintf("%s=%g %s", sat, v, izvor))
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

// Kad popis kvarova izbaci vodostaj izvora za koji se u kodu zna da protok
// dolazi iz tog vodostaja ili istog uređaja, isti sati satnog protoka tog
// izvora odlaze u -kvar — i za vremenski redak (uključivo sat u kojem je
// vodostaj bio fizički nemoguć) i za redak s rasponom vodostaja. Protok
// drugog izvora i temperatura istog izvora ostaju, sirotana nema, a micanje
// retka vraća oba niza.
func TestKvarVodostajaOdvajaProtokIstogIzvora(t *testing.T) {
	for _, izvor := range []string{"hv-uzivo", "mletva-uzivo", "geolux", "geolux-seba", "geolux-radar", "geolux-uzivo", "geolux-radar-L1"} {
		t.Run(izvor, func(t *testing.T) {
			koren := t.TempDir()
			baza := filepath.Join(t.TempDir(), "arhiva.db")
			d := filepath.Join(koren, "bistrica", "potocic")
			zapisiDatoteku(t, filepath.Join(d, "potocic_"+izvor+"_vodostaj_satni_2025.csv"),
				"vrijeme_utc;vodostaj_cm\n"+
					"2025-03-01 01:00:00;48\n"+
					"2025-03-01 02:00:00;12\n"+ // vremenski kvar
					"2025-03-01 03:00:00;-2270\n"+ // nemoguća vrijednost unutar vremenskog kvara
					"2025-03-01 04:00:00;50\n"+
					"2025-03-01 05:00:00;-80\n"+ // kvar po rasponu vodostaja
					"2025-03-01 06:00:00;49\n")
			zapisiDatoteku(t, filepath.Join(d, "potocic_"+izvor+"_protok_satni_2025.csv"),
				"vrijeme_utc;protok_m3s\n"+
					"2025-03-01 01:00:00;1.2\n"+
					"2025-03-01 02:00:00;0\n"+
					"2025-03-01 03:00:00;0\n"+
					"2025-03-01 04:00:00;1.5\n"+
					"2025-03-01 05:00:00;0\n"+
					"2025-03-01 06:00:00;0\n") // ispravan vodostaj, nula protoka ostaje
			zapisiDatoteku(t, filepath.Join(d, "potocic_"+izvor+"_temperatura_satni_2025.csv"),
				"vrijeme_utc;temperatura_c\n"+
					"2025-03-01 02:00:00;8.5\n"+
					"2025-03-01 05:00:00;8.6\n")
			// drugi izvor daje ispravan protok u 02 h i ne smije biti dirnut
			zapisiDatoteku(t, filepath.Join(d, "potocic_his2000_protok_satni_2025.csv"),
				"vrijeme_utc;protok_m3s\n2025-03-01 02:00:00;1.4\n")
			zapisiDatoteku(t, filepath.Join(koren, datotekaKvarova), glavaKvarova+
				"potocic;"+izvor+";vodostaj;2025-03-01 02:00;2025-03-01 03:00;;;zaglavio uređaj\n"+
				"potocic;"+izvor+";vodostaj;;;-90;-70;lažni pad na -80\n")

			iz, err := Izgradi(koren, baza, "potocic", nil)
			if err != nil {
				t.Fatal(err)
			}
			if len(iz.Sirotani) != 0 {
				t.Fatalf("sirotani: %+v", iz.Sirotani)
			}
			db, err := sql.Open("sqlite", baza)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()

			// zimsko vrijeme u Zagrebu je UTC+1: 01..06 lokalno su 00..05 UTC
			if got := nizVrijednosti(t, db, "potocic", izvor, "protok"); !slices.Equal(got, []string{"00=1.2", "03=1.5", "05=0"}) {
				t.Errorf("dobri protok: %v, želim [00=1.2 03=1.5 05=0]", got)
			}
			if got := nizVrijednosti(t, db, "potocic", Kvarni(izvor), "protok"); !slices.Equal(got, []string{"01=0", "02=0", "04=0"}) {
				t.Errorf("protok u kvaru: %v, želim [01=0 02=0 04=0]", got)
			}
			if got := nizVrijednosti(t, db, "potocic", "his2000", "protok"); !slices.Equal(got, []string{"01=1.4"}) {
				t.Errorf("protok drugog izvora: %v, želim [01=1.4]", got)
			}
			if got := nizVrijednosti(t, db, "potocic", izvor, "temperatura"); !slices.Equal(got, []string{"01=8.5", "04=8.6"}) {
				t.Errorf("temperatura je dirana: %v", got)
			}
			if got := spojProtoka(t, db, "potocic"); !slices.Contains(got, "01=1.4 his2000") || slices.ContainsFunc(got, func(s string) bool {
				return s == "02=0 "+izvor || s == "04=0 "+izvor
			}) {
				t.Errorf("spoj protoka: %v", got)
			}
			if o, err := Sirotani(db, koren); err != nil || len(o) != 0 {
				t.Errorf("Sirotani: %+v (%v)", o, err)
			}

			// micanje popisa kvarova vraća protok i briše -kvar
			zapisiDatoteku(t, filepath.Join(koren, datotekaKvarova), glavaKvarova)
			if iz, err := Izgradi(koren, baza, "potocic", nil); err != nil || len(iz.Sirotani) != 0 {
				t.Fatalf("ponovna gradnja bez kvara: %+v (%v)", iz.Sirotani, err)
			}
			if got := nizVrijednosti(t, db, "potocic", izvor, "protok"); len(got) != 6 {
				t.Errorf("nakon micanja kvara ostalo %d protoka, želim 6: %v", len(got), got)
			}
			if n := broj(t, db, `SELECT count(*) FROM nizovi WHERE letva='potocic' AND izvor=? AND velicina='protok'`, Kvarni(izvor)); n != 0 {
				t.Errorf("niz -kvar za protok ostao je u arhivi (%d)", n)
			}
		})
	}
}

// Za izvore kod kojih se u kodu ne zna sigurno da je protok izračunat iz tog
// vodostaja (službeni i mješoviti nizovi, uvezeni portali, ručna očitanja i
// nepoznati izvori) kvar vodostaja nikad ne izbacuje protok. Ni dnevni protok
// izvora s popisa ne dira se pravilom satnog kvara vodostaja.
func TestKvarVodostajaNeDiraNepoznateISluzbeneIzvore(t *testing.T) {
	izvori := []string{
		"his2000", "vituki", "danubehis", "pegelonline",
		"letva-dhmz", "letva-hv", "cop", "cop-rucno",
		"arso-uzivo", "arso", "ehyd", "rhmz", "nepoznati-izvor",
	}
	for _, izvor := range izvori {
		t.Run(izvor, func(t *testing.T) {
			koren := t.TempDir()
			baza := filepath.Join(t.TempDir(), "arhiva.db")
			d := filepath.Join(koren, "bistrica", "potocic")
			zapisiDatoteku(t, filepath.Join(d, "potocic_"+izvor+"_vodostaj_satni_2025.csv"),
				"vrijeme_utc;vodostaj_cm\n"+
					"2025-03-01 01:00:00;100\n"+
					"2025-03-01 02:00:00;999\n"+
					"2025-03-01 03:00:00;101\n")
			zapisiDatoteku(t, filepath.Join(d, "potocic_"+izvor+"_protok_satni_2025.csv"),
				"vrijeme_utc;protok_m3s\n"+
					"2025-03-01 01:00:00;10\n"+
					"2025-03-01 02:00:00;11\n"+
					"2025-03-01 03:00:00;12\n")
			zapisiDatoteku(t, filepath.Join(koren, datotekaKvarova), glavaKvarova+
				"potocic;"+izvor+";vodostaj;2025-03-01 02:00;2025-03-01 02:00;;;vremenski\n"+
				"potocic;"+izvor+";vodostaj;;;900;;raspon\n")

			if _, err := Izgradi(koren, baza, "potocic", nil); err != nil {
				t.Fatal(err)
			}
			db, err := sql.Open("sqlite", baza)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			if got := nizVrijednosti(t, db, "potocic", izvor, "vodostaj"); len(got) != 2 {
				t.Errorf("vodostaj nije odvojen: %v", got)
			}
			if got := nizVrijednosti(t, db, "potocic", izvor, "protok"); len(got) != 3 {
				t.Errorf("protok nepoznatog/službenog izvora %s je odvojen: %v", izvor, got)
			}
			if n := broj(t, db, `SELECT count(*) FROM nizovi WHERE letva='potocic' AND izvor=? AND velicina='protok'`, Kvarni(izvor)); n != 0 {
				t.Errorf("stvoren je -kvar za protok izvora %s", izvor)
			}
		})
	}

	// dnevni protok (srednjak) i nastavci -kvar/-ispravljeno ne prate kvar vodostaja
	for _, niz := range []*niz{
		{izvor: "geolux-uzivo-kvar", velicina: "protok", vrsta: "satni", pravila: []pravilo{{izvor: "geolux-uzivo-kvar", velicina: "vodostaj", od: 1, do: 2}}},
		{izvor: "hv-uzivo-ispravljeno", velicina: "protok", vrsta: "satni", pravila: []pravilo{{izvor: "hv-uzivo-ispravljeno", velicina: "vodostaj", od: 1, do: 2}}},
	} {
		if len(pravilaNiza(niz)) != 0 {
			t.Errorf("izvor %s ne smije naslijediti kvar vodostaja", niz.izvor)
		}
	}
	koren := t.TempDir()
	baza := filepath.Join(t.TempDir(), "arhiva.db")
	d := filepath.Join(koren, "bistrica", "potocic")
	zapisiDatoteku(t, filepath.Join(d, "potocic_geolux-radar_vodostaj_satni_2025.csv"),
		"vrijeme_utc;vodostaj_cm\n2025-03-01 01:00:00;-372\n2025-03-01 02:00:00;50\n")
	zapisiDatoteku(t, filepath.Join(d, "potocic_geolux-radar_protok_srednjak_2025.csv"),
		"datum;protok_m3s\n2025-03-01;2.5\n")
	zapisiDatoteku(t, filepath.Join(koren, datotekaKvarova), glavaKvarova+
		"potocic;geolux-radar;vodostaj;2025-03-01 00:00;2025-03-01 01:30;;;kvar\n")
	if _, err := Izgradi(koren, baza, "potocic", nil); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", baza)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if got := nizVrijednosti(t, db, "potocic", "geolux-radar", "protok"); !slices.Equal(got, []string{"00=2.5"}) {
		t.Errorf("dnevni protok je diran satnim kvarom: %v", got)
	}
}

// Kad kvar vodostaja odvoji sve sate protoka istog izvora, cijeli niz
// protoka prelazi u -kvar i miče se iz arhive, a spoj ostaje prazan.
func TestKvarVodostajaOdvajaCijeliProtok(t *testing.T) {
	koren := t.TempDir()
	baza := filepath.Join(t.TempDir(), "arhiva.db")
	d := filepath.Join(koren, "bistrica", "potocic")
	zapisiDatoteku(t, filepath.Join(d, "potocic_geolux-radar_vodostaj_satni_2025.csv"),
		"vrijeme_utc;vodostaj_cm\n2025-03-01 01:00:00;-372\n2025-03-01 02:00:00;-372\n")
	zapisiDatoteku(t, filepath.Join(d, "potocic_geolux-radar_protok_satni_2025.csv"),
		"vrijeme_utc;protok_m3s\n2025-03-01 01:00:00;0\n2025-03-01 02:00:00;0\n")
	if _, err := Izgradi(koren, baza, "potocic", nil); err != nil {
		t.Fatal(err)
	}
	zapisiDatoteku(t, filepath.Join(koren, datotekaKvarova), glavaKvarova+
		"potocic;geolux-radar;vodostaj;;;-380;-360;cijeli niz u kvaru\n")
	iz, err := Izgradi(koren, baza, "potocic", nil)
	if err != nil {
		t.Fatal(err)
	}
	want := []NizUKvaru{
		{Letva: "potocic", Izvor: "geolux-radar", Velicina: "vodostaj", Vrsta: "satni", Zapisa: 2},
		{Letva: "potocic", Izvor: "geolux-radar", Velicina: "protok", Vrsta: "satni", Zapisa: 2},
	}
	if !slices.Equal(iz.CijeliUKvar, want) {
		t.Errorf("CijeliUKvar = %+v, želim %+v", iz.CijeliUKvar, want)
	}
	db, err := sql.Open("sqlite", baza)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if got := nizVrijednosti(t, db, "potocic", "geolux-radar", "protok"); len(got) != 0 {
		t.Errorf("izvorni protok ostao: %v", got)
	}
	if got := nizVrijednosti(t, db, "potocic", "geolux-radar-kvar", "protok"); !slices.Equal(got, []string{"00=0", "01=0"}) {
		t.Errorf("protok u -kvar: %v", got)
	}
	if got := spojProtoka(t, db, "potocic"); len(got) != 0 {
		t.Errorf("spoj protoka nije prazan: %v", got)
	}
}

// Kvar vodostaja na izvoru s popisa kad letva uopće nema niz protoka tog
// izvora radi bez greške i ne stvara prazan niz protoka.
func TestKvarVodostajaBezNizaProtoka(t *testing.T) {
	koren := t.TempDir()
	baza := filepath.Join(t.TempDir(), "arhiva.db")
	d := filepath.Join(koren, "bistrica", "potocic")
	zapisiDatoteku(t, filepath.Join(d, "potocic_hv-uzivo_vodostaj_satni_2025.csv"),
		"vrijeme_utc;vodostaj_cm\n2025-03-01 01:00:00;50\n2025-03-01 02:00:00;-372\n")
	zapisiDatoteku(t, filepath.Join(koren, datotekaKvarova), glavaKvarova+
		"potocic;hv-uzivo;vodostaj;;;-380;-360;kvar\n")
	if _, err := Izgradi(koren, baza, "potocic", nil); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", baza)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if n := broj(t, db, `SELECT count(*) FROM nizovi WHERE velicina='protok'`); n != 0 {
		t.Errorf("stvoren niz protoka bez datoteke (%d)", n)
	}
}

// Gradnja arhive bez kvarova vodostaja na izvorima koji protok računaju iz
// njega daje potpuno isti sadržaj nizova, očitanja, spoja i paketa.
func TestGradnjaBezTakvihKvarovaDajeIstiIshod(t *testing.T) {
	koren := t.TempDir()
	baza := filepath.Join(t.TempDir(), "arhiva.db")
	d := filepath.Join(koren, "bistrica", "rijecica")
	zapisiDatoteku(t, filepath.Join(d, "rijecica_his2000_vodostaj_satni_2025.csv"),
		"vrijeme_utc;vodostaj_cm\n2025-03-01 01:00:00;110\n2025-03-01 02:00:00;112\n")
	zapisiDatoteku(t, filepath.Join(d, "rijecica_his2000_protok_satni_2025.csv"),
		"vrijeme_utc;protok_m3s\n2025-03-01 01:00:00;25\n2025-03-01 02:00:00;26\n")
	zapisiDatoteku(t, filepath.Join(d, "rijecica_letva-dhmz_vodostaj_satni_2025.csv"),
		"vrijeme_utc;vodostaj_cm\n2025-03-01 01:00:00;111\n2025-03-01 02:00:00;999\n")
	zapisiDatoteku(t, filepath.Join(d, "rijecica_letva-dhmz_protok_satni_2025.csv"),
		"vrijeme_utc;protok_m3s\n2025-03-01 01:00:00;24\n2025-03-01 02:00:00;27\n")
	zapisiDatoteku(t, filepath.Join(d, "rijecica_hv-uzivo_vodostaj_satni_2025.csv"),
		"vrijeme_utc;vodostaj_cm\n2025-03-01 01:00:00;109\n2025-03-01 02:00:00;113\n")
	zapisiDatoteku(t, filepath.Join(d, "rijecica_hv-uzivo_protok_satni_2025.csv"),
		"vrijeme_utc;protok_m3s\n2025-03-01 01:00:00;23\n2025-03-01 02:00:00;28\n")
	zapisiDatoteku(t, filepath.Join(koren, datotekaKvarova), glavaKvarova+
		"rijecica;letva-dhmz;vodostaj;2025-03-01 02:00;2025-03-01 02:00;;;kvar telemetrije\n"+
		"rijecica;hv-uzivo;protok;2025-03-01 02:00;2025-03-01 02:00;;;izričit kvar protoka\n")

	iz, err := Izgradi(koren, baza, "rijecica", nil)
	if err != nil {
		t.Fatal(err)
	}
	if iz.Nizova != 8 || iz.Ocitanja != 12 || iz.Spojenih != 4 || len(iz.Sirotani) != 0 {
		t.Fatalf("izvještaj = %+v, želim 8 nizova, 12 očitanja, 4 spojena", iz)
	}
	db, err := sql.Open("sqlite", baza)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if got := nizVrijednosti(t, db, "rijecica", "letva-dhmz", "vodostaj"); !slices.Equal(got, []string{"00=111"}) {
		t.Errorf("letva-dhmz vodostaj: %v", got)
	}
	if got := nizVrijednosti(t, db, "rijecica", "letva-dhmz-kvar", "vodostaj"); !slices.Equal(got, []string{"01=999"}) {
		t.Errorf("letva-dhmz-kvar vodostaj: %v", got)
	}
	if got := nizVrijednosti(t, db, "rijecica", "letva-dhmz", "protok"); !slices.Equal(got, []string{"00=24", "01=27"}) {
		t.Errorf("letva-dhmz protok: %v", got)
	}
	if got := nizVrijednosti(t, db, "rijecica", "hv-uzivo", "vodostaj"); !slices.Equal(got, []string{"00=109", "01=113"}) {
		t.Errorf("hv-uzivo vodostaj: %v", got)
	}
	if got := nizVrijednosti(t, db, "rijecica", "hv-uzivo", "protok"); !slices.Equal(got, []string{"00=23"}) {
		t.Errorf("hv-uzivo protok: %v", got)
	}
	if got := nizVrijednosti(t, db, "rijecica", "hv-uzivo-kvar", "protok"); !slices.Equal(got, []string{"01=28"}) {
		t.Errorf("hv-uzivo-kvar protok: %v", got)
	}
	if got := spojProtoka(t, db, "rijecica"); !slices.Equal(got, []string{"00=25 his2000", "01=26 his2000"}) {
		t.Errorf("spoj protoka: %v", got)
	}

	// ponovna gradnja daje identičan paket i otisak
	var p1, p2 bytes.Buffer
	m1, err := Izvezi(db, "rijecica", 1, "cvor-a", &p1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Izgradi(koren, baza, "rijecica", nil); err != nil {
		t.Fatal(err)
	}
	m2, err := Izvezi(db, "rijecica", 1, "cvor-a", &p2)
	if err != nil {
		t.Fatal(err)
	}
	if m1.Otisak != m2.Otisak || m1.Nizova != m2.Nizova || m1.Zapisa != m2.Zapisa {
		t.Errorf("otisak se promijenio: %+v vs %+v", m1, m2)
	}
}

// Primljen paket s protokom koji naknadni kvar vodostaja premjesti u -kvar
// ne prijavljuje gubitak pri ponovnoj gradnji, jer sati ostaju u istoj skupini.
func TestKvarVodostajaNeJavljaGubitakPrimljenogProtoka(t *testing.T) {
	koren := t.TempDir()
	izdBaza := filepath.Join(t.TempDir(), "izd.db")
	primBaza := filepath.Join(t.TempDir(), "prim.db")
	d := filepath.Join(koren, "bistrica", "potocic")
	zapisiDatoteku(t, filepath.Join(d, "potocic_geolux-uzivo_vodostaj_satni_2025.csv"),
		"vrijeme_utc;vodostaj_cm\n"+
			"2025-03-01 01:00:00;50\n2025-03-01 02:00:00;10\n2025-03-01 03:00:00;10\n"+
			"2025-03-01 04:00:00;10\n2025-03-01 05:00:00;10\n2025-03-01 06:00:00;52\n")
	zapisiDatoteku(t, filepath.Join(d, "potocic_geolux-uzivo_protok_satni_2025.csv"),
		"vrijeme_utc;protok_m3s\n"+
			"2025-03-01 01:00:00;1.2\n2025-03-01 02:00:00;0\n2025-03-01 03:00:00;0\n"+
			"2025-03-01 04:00:00;0\n2025-03-01 05:00:00;0\n2025-03-01 06:00:00;1.3\n")
	if _, err := Izgradi(koren, izdBaza, "potocic", nil); err != nil {
		t.Fatal(err)
	}
	dbIzd, err := sql.Open("sqlite", izdBaza)
	if err != nil {
		t.Fatal(err)
	}
	defer dbIzd.Close()
	var buf bytes.Buffer
	if _, err := Izvezi(dbIzd, "potocic", 1, "cvor-a", &buf); err != nil {
		t.Fatal(err)
	}
	paket, err := Procitaj(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatal(err)
	}
	dbPrim, err := sql.Open("sqlite", AdresaZaPisanje(primBaza))
	if err != nil {
		t.Fatal(err)
	}
	defer dbPrim.Close()
	if err := PripremiPraznu(dbPrim); err != nil {
		t.Fatal(err)
	}
	if err := Ugradi(dbPrim, primBaza, paket); err != nil {
		t.Fatal(err)
	}

	zapisiDatoteku(t, filepath.Join(koren, datotekaKvarova), glavaKvarova+
		"potocic;geolux-uzivo;vodostaj;2025-03-01 02:00;2025-03-01 05:00;;;zaglavio uređaj\n")
	if _, err := Izgradi(koren, primBaza, "potocic", nil); err != nil {
		t.Fatalf("gradnja s kvarom vodostaja nad primljenim paketom pala: %v", err)
	}
	if got := nizVrijednosti(t, dbPrim, "potocic", "geolux-uzivo-kvar", "protok"); len(got) != 4 {
		t.Errorf("protok u -kvar: %v, želim 4 sata", got)
	}
}
