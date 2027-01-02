package web

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
	"gocop/internal/repository"
)

// Izvoz očitanja za ispravak na letvi bez kote nule koja prima m n. J. m. ne
// smije staviti kotu u stupac vodostaj_cm, nego u kota_m; povratni uvoz bez
// izmjena ne mijenja ništa, izmjena u metrima prolazi, a stare datoteke bez
// stupca kota_m i dalje se učitavaju.
func TestOcitanjaCSVKotaBezNule(t *testing.T) {
	p := noviPosluziteljOcitanja(t)
	ctx := context.Background()
	uprava := &models.UserPermissions{User: *p.osobe["uprava"], IsGlobalAdmin: true}
	st := p.letva
	st.AkumulacijaRetencija = true
	st.ZeroDatum = nil
	if err := p.stations.UpdateStation(ctx, uprava, st); err != nil {
		t.Fatal(err)
	}
	kad := time.Date(2026, 4, 10, 7, 0, 0, 0, models.Zagreb)
	rd := p.upisi(t, "dežurni", kad, 21638, func(r *models.Reading) {
		r.Jedinica = models.JedinicaM
	})
	// Ranije očitanje u cm na istoj letvi bez nule ostaje u vodostaj_cm, a kota_m je prazno.
	stariCm := p.upisi(t, "dežurni", kad.Add(-time.Hour), 412, nil)

	put := "/readings/station/" + st.ID.String()
	w := p.posalji("dežurni", http.MethodGet, put+"/ocitanja.csv", nil, "")
	if w.Code != http.StatusOK {
		t.Fatalf("izvoz: %d %s", w.Code, w.Body.String())
	}
	izvezeno := w.Body.String()
	redci := citajCSV(t, izvezeno)
	if len(redci) != 3 {
		t.Fatalf("očekivano zaglavlje i 2 retka, dobiveno %d: %q", len(redci), redci)
	}
	iCm := slices.Index(redci[0], "vodostaj_cm")
	iKota := slices.Index(redci[0], "kota_m")
	if iCm < 0 {
		t.Fatalf("nema stupca vodostaj_cm u %q", redci[0])
	}
	if redci[1][0] != stariCm.ID.String() || redci[1][iCm] != "412" || redci[1][iKota] != "" {
		t.Fatalf("ranije očitanje u cm: vodostaj_cm=%q kota_m=%q", redci[1][iCm], redci[1][iKota])
	}
	if redci[2][iCm] != "" {
		t.Fatalf("kota je završila u stupcu vodostaj_cm=%q (zaglavlje %q)", redci[2][iCm], redci[0])
	}
	if iKota < 0 || redci[2][iKota] != "216,38" {
		t.Fatalf("stupac kota_m=%d vrijednost=%q, želim 216,38", iKota, redci[2])
	}

	// Izvoz pa uvoz iste datoteke bez izmjene ne smije promijeniti ništa.
	w = p.datoteka(t, "dežurni", put+"/ocitanja/uvoz", "jezerce.csv", izvezeno, nil)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "Datoteka ne mijenja nijedno očitanje.") {
		t.Fatalf("povratak bez izmjena: %d\n%s", w.Code, w.Body.String())
	}

	// Izmjena kote u metrima (216,38 -> 216,45) pokazuje promjenu u m n. J. m. i potvrđuje se.
	izmijenjeno := strings.Replace(izvezeno, ";216,38", ";216,45", 1)
	w = p.datoteka(t, "dežurni", put+"/ocitanja/uvoz", "jezerce.csv", izmijenjeno, nil)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "216,38 m n. J. m.") || !strings.Contains(w.Body.String(), "216,45 m n. J. m.") {
		t.Fatalf("pregled izmjene kote: %d\n%s", w.Code, w.Body.String())
	}
	akcija, polja := poslaniObrazac(t, w.Body.String())
	w = p.obrazac("dežurni", akcija, polja)
	if w.Code != http.StatusSeeOther || !strings.Contains(w.Header().Get("Location"), "success=") {
		t.Fatalf("potvrda izmjene kote: %d %q", w.Code, w.Header().Get("Location"))
	}
	poslije, err := p.ocitanja.Get(ctx, rd.ID)
	if err != nil || poslije.LevelCm == nil || *poslije.LevelCm != 21645 || poslije.Jedinica != models.JedinicaM || !poslije.JeKota() {
		t.Fatalf("nakon potvrde: %+v (%v)", poslije, err)
	}

	// Excel cijeli metar (216,00) zna spremiti kao „216” bez decimala.
	cijeliMetar := strings.Replace(izvezeno, ";216,38", ";216", 1)
	w = p.datoteka(t, "dežurni", put+"/ocitanja/uvoz", "jezerce.csv", cijeliMetar, nil)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "216,00 m n. J. m.") {
		t.Fatalf("cijeli metar bez decimala: %d\n%s", w.Code, w.Body.String())
	}

	// Stara datoteka bez stupca kota_m (kota u vodostaj_cm) i dalje se učitava:
	// bez izmjene ne mijenja ništa, a s izmjenom u cm kote prolazi.
	staraBezIzmjene := "id;vrijeme;vodostaj_cm;nizvodni_cm;ocitao;napomena;obrisi\n" +
		rd.ID.String() + ";2026-04-10 07:00;21645;;;;\n"
	w = p.datoteka(t, "dežurni", put+"/ocitanja/uvoz", "stara.csv", staraBezIzmjene, nil)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "Datoteka ne mijenja nijedno očitanje.") {
		t.Fatalf("stara datoteka bez izmjene: %d\n%s", w.Code, w.Body.String())
	}
	staraSIzmjenom := "id;vrijeme;vodostaj_cm;nizvodni_cm;ocitao;napomena;obrisi\n" +
		rd.ID.String() + ";2026-04-10 07:00;21650;;;;\n"
	w = p.datoteka(t, "dežurni", put+"/ocitanja/uvoz", "stara.csv", staraSIzmjenom, nil)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "216,50 m n. J. m.") {
		t.Fatalf("stara datoteka s izmjenom: %d\n%s", w.Code, w.Body.String())
	}
	akcija, polja = poslaniObrazac(t, w.Body.String())
	w = p.obrazac("dežurni", akcija, polja)
	if w.Code != http.StatusSeeOther || !strings.Contains(w.Header().Get("Location"), "success=") {
		t.Fatalf("potvrda stare datoteke: %d %q", w.Code, w.Header().Get("Location"))
	}
	poslije, err = p.ocitanja.Get(ctx, rd.ID)
	if err != nil || poslije.LevelCm == nil || *poslije.LevelCm != 21650 || poslije.Jedinica != models.JedinicaM {
		t.Fatalf("nakon potvrde stare datoteke: %+v (%v)", poslije, err)
	}
}

// Izvoz i uvoz kote na letvi s kotom nule, nizvodne kote na objektu te
// odbijanje krivih unosa u stupcima kote.
func TestOcitanjaCSVKotaSNulomObjektIGreske(t *testing.T) {
	p := noviPosluziteljOcitanja(t)
	ctx := context.Background()
	uprava := &models.UserPermissions{User: *p.osobe["uprava"], IsGlobalAdmin: true}
	nula := 210.0
	st := p.letva
	st.AkumulacijaRetencija = true
	st.ZeroDatum = &nula
	st.ZeroDatumSystem = models.ZeroDatumSystemOld
	if err := p.stations.UpdateStation(ctx, uprava, st); err != nil {
		t.Fatal(err)
	}
	kad := time.Date(2026, 4, 11, 7, 0, 0, 0, models.Zagreb)
	rd := p.upisi(t, "dežurni", kad, 21638, func(r *models.Reading) {
		r.Jedinica = models.JedinicaM
	})
	put := "/readings/station/" + st.ID.String()

	// Letva s kotom nule izvozi cm na letvi (638) u vodostaj_cm, kota_m prazno;
	// povratak bez izmjena ne mijenja ništa i čuva upisanu kotu.
	w := p.posalji("dežurni", http.MethodGet, put+"/ocitanja.csv", nil, "")
	if w.Code != http.StatusOK {
		t.Fatalf("izvoz s nulom: %d", w.Code)
	}
	redci := citajCSV(t, w.Body.String())
	iCm, iKota := slices.Index(redci[0], "vodostaj_cm"), slices.Index(redci[0], "kota_m")
	if redci[1][iCm] != "638" || iKota != -1 {
		t.Fatalf("letva s nulom: vodostaj_cm=%q iKota=%d", redci[1][iCm], iKota)
	}
	w = p.datoteka(t, "dežurni", put+"/ocitanja/uvoz", "nula.csv", w.Body.String(), nil)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "Datoteka ne mijenja nijedno očitanje.") {
		t.Fatalf("povratak s nulom: %d\n%s", w.Code, w.Body.String())
	}

	// Izmjena preko stupca kota_m (uz prazan vodostaj_cm) preračuna se u cm i sačuva kotu.
	kotaCsv := "id;vrijeme;vodostaj_cm;kota_m\n" + rd.ID.String() + ";2026-04-11 07:00;;216,45 m n. J. m.\n"
	w = p.datoteka(t, "dežurni", put+"/ocitanja/uvoz", "kota.csv", kotaCsv, nil)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "638 cm") || !strings.Contains(w.Body.String(), "645 cm") {
		t.Fatalf("pregled kota_m s nulom: %d\n%s", w.Code, w.Body.String())
	}
	akcija, polja := poslaniObrazac(t, w.Body.String())
	w = p.obrazac("dežurni", akcija, polja)
	if w.Code != http.StatusSeeOther || !strings.Contains(w.Header().Get("Location"), "success=") {
		t.Fatalf("potvrda kota_m s nulom: %d %q", w.Code, w.Header().Get("Location"))
	}
	poslije, err := p.ocitanja.Get(ctx, rd.ID)
	if err != nil || poslije.LevelCm == nil || *poslije.LevelCm != 645 || poslije.KotaCm == nil || *poslije.KotaCm != 21645 || poslije.Jedinica != models.JedinicaM {
		t.Fatalf("nakon kota_m s nulom: %+v (%v)", poslije, err)
	}

	// Objekt s nizvodnom letvom bez nule (kota u nizvodna_kota_m).
	nizv := &models.Station{ID: uuid.New(), Code: "nizvodna-ak", Name: "Nizvodna akumulacija", AkumulacijaRetencija: true}
	if err := p.stations.CreateStation(ctx, uprava, nizv, ""); err != nil {
		t.Fatal(err)
	}
	obj := &models.Structure{ID: uuid.New(), Code: "ustava-ak", Name: "Ustava Jezerce", Kind: models.StructureKindSluice,
		SectorID: "P", AreaID: 1, StationID: st.ID.String(), StationDownID: nizv.ID.String()}
	if err := p.structures.Create(ctx, uprava, obj); err != nil {
		t.Fatal(err)
	}
	cm1, cm2 := 640, 21520
	rdObj := &models.Reading{
		StructureID: obj.ID.String(), MeasuredAt: kad.UTC(),
		LevelCm: &cm1, Jedinica: models.JedinicaCm,
		Level2Cm: &cm2, Jedinica2: models.JedinicaM,
		Source: models.ReadingSourceManual,
	}
	if err := p.readings.Create(ctx, uprava, rdObj); err != nil {
		t.Fatal(err)
	}
	putObj := "/readings/structure/" + obj.ID.String()
	w = p.posalji("uprava", http.MethodGet, putObj+"/ocitanja.csv", nil, "")
	if w.Code != http.StatusOK {
		t.Fatalf("izvoz objekta: %d %s", w.Code, w.Body.String())
	}
	izvozObj := w.Body.String()
	redciObj := citajCSV(t, izvozObj)
	iNizCm, iNizKota := slices.Index(redciObj[0], "nizvodni_cm"), slices.Index(redciObj[0], "nizvodna_kota_m")
	if redciObj[1][iNizCm] != "" || iNizKota < 0 || redciObj[1][iNizKota] != "215,20" {
		t.Fatalf("objekt: nizvodni_cm=%q nizvodna_kota_m=%q", redciObj[1][iNizCm], redciObj[1][iNizKota])
	}
	w = p.datoteka(t, "uprava", putObj+"/ocitanja/uvoz", "obj.csv", izvozObj, nil)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "Datoteka ne mijenja nijedno očitanje.") {
		t.Fatalf("objekt bez izmjena: %d\n%s", w.Code, w.Body.String())
	}
	izmjObj := strings.Replace(izvozObj, ";215,20", ";215,35", 1)
	w = p.datoteka(t, "uprava", putObj+"/ocitanja/uvoz", "obj.csv", izmjObj, nil)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "215,35 m n. J. m.") {
		t.Fatalf("pregled nizvodne kote: %d\n%s", w.Code, w.Body.String())
	}
	akcija, polja = poslaniObrazac(t, w.Body.String())
	w = p.obrazac("uprava", akcija, polja)
	if w.Code != http.StatusSeeOther || !strings.Contains(w.Header().Get("Location"), "success=") {
		t.Fatalf("potvrda nizvodne kote: %d %q", w.Code, w.Header().Get("Location"))
	}
	sveObj, err := p.readings.List(ctx, repository.ReadingFilter{StructureID: obj.ID.String()})
	if err != nil || len(sveObj) != 1 || sveObj[0].Level2Cm == nil || *sveObj[0].Level2Cm != 21535 || sveObj[0].Jedinica2 != models.JedinicaM {
		t.Fatalf("nakon potvrde nizvodne kote: %+v (%v)", sveObj, err)
	}

	// Greške: oba stupca popunjena, loš broj / previše decimala, kota na običnoj letvi, kriva potvrda.
	for _, slucaj := range []struct {
		opis, csv, trazi string
	}{
		{"oba stupca", "id;vrijeme;vodostaj_cm;kota_m\n" + rd.ID.String() + ";2026-04-11 07:00;645;216,45\n", "ne oba"},
		{"decimale u vodostaj_cm", "id;vrijeme;vodostaj_cm;kota_m\n" + rd.ID.String() + ";2026-04-11 07:00;216,45;\n", "punim centimetrima"},
		{"tri decimale", "id;vrijeme;vodostaj_cm;kota_m\n" + rd.ID.String() + ";2026-04-11 07:00;;216,456\n", "najviše dvije decimale"},
		{"nije broj", "id;vrijeme;vodostaj_cm;kota_m\n" + rd.ID.String() + ";2026-04-11 07:00;;abc\n", "nije broj"},
		{"izvan raspona", "id;vrijeme;vodostaj_cm;kota_m\n" + rd.ID.String() + ";2026-04-11 07:00;;12,50\n", "izvan raspona"},
		{"kota u cm na letvi s nulom", "id;vrijeme;vodostaj_cm;kota_m\n" + rd.ID.String() + ";2026-04-11 07:00;21645;\n", "izgleda kao kota vode"},
		{"oba nizvodna", "id;vrijeme;vodostaj_cm;nizvodni_cm;nizvodna_kota_m\n" + rd.ID.String() + ";2026-04-11 07:00;645;100;215,20\n", "ne oba"},
		{"loša nizvodna kota", "id;vrijeme;vodostaj_cm;nizvodna_kota_m\n" + rd.ID.String() + ";2026-04-11 07:00;645;xyz\n", "nije broj"},
	} {
		w := p.datoteka(t, "dežurni", put+"/ocitanja/uvoz", "los.csv", slucaj.csv, nil)
		if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), slucaj.trazi) {
			t.Errorf("%s: očekivano %q u odgovoru (%d)", slucaj.opis, slucaj.trazi, w.Code)
		}
	}

	// Obična letva (bez AkumulacijaRetencija) odbija kota_m.
	st.AkumulacijaRetencija = false
	if err := p.stations.UpdateStation(ctx, uprava, st); err != nil {
		t.Fatal(err)
	}
	w = p.datoteka(t, "dežurni", put+"/ocitanja/uvoz", "obicna.csv",
		"id;vrijeme;vodostaj_cm;kota_m\n"+rd.ID.String()+";2026-04-11 07:00;;216,45\n", nil)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "Akumulacija ili retencija") {
		t.Errorf("obična letva primila kota_m: %d", w.Code)
	}
	// Potvrda bez promjene (isti preračunati vodostaj preko kote) preskače bez greške.
	st.AkumulacijaRetencija = true
	if err := p.stations.UpdateStation(ctx, uprava, st); err != nil {
		t.Fatal(err)
	}
	poslije, err = p.ocitanja.Get(ctx, rd.ID)
	if err != nil {
		t.Fatal(err)
	}
	forma := url.Values{
		"id": {rd.ID.String()}, "stanje": {stanjeOcitanja(*poslije)}, "polja": {"vodostaj"},
		"vodostaj": {"21645"}, "jedinica": {models.JedinicaM}, "iz_kote": {"1"},
	}
	w = p.obrazac("dežurni", put+"/ocitanja/potvrdi", forma)
	if w.Code != http.StatusSeeOther || !strings.Contains(w.Header().Get("Location"), "Nijedan+redak+nije+promijenjen") {
		t.Errorf("potvrda nepromijenjene kote: %d %q", w.Code, w.Header().Get("Location"))
	}
	// Objekt bez povezane letve odbija kotu u stupcu kota_m.
	if _, err := provjeriKotuIzDatoteke(nil, 21645, "kota_m"); err == nil || !strings.Contains(err.Error(), "kota_m") {
		t.Errorf("provjeriKotuIzDatoteke(nil): %v", err)
	}
	// Kvar pisanja u izlaz CSV-a vraća grešku iz pisiOcitanjaCSV.
	kvar := errWriterCSV{}
	if err := pisiOcitanjaCSV(kvar, []string{strings.Repeat("a", 5000)}, []models.Reading{rd}, nil, true, false); err == nil {
		t.Error("pisiOcitanjaCSV bez greške pri pokvarenom izlazu")
	}
}

type errWriterCSV struct{}

func (errWriterCSV) Write([]byte) (int, error) { return 0, errors.New("prekid pisanja") }
