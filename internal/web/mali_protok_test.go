package web

import (
	"archive/zip"
	"bytes"
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
	"gocop/internal/xlsxw"
)

// Stranica Prognoze: mali protok ne smije ispasti 0 u uVelicini ni opisiLetve,
// dok protok manji od 5 l/s (0,004 m³/s) smije ostati 0.
func TestMaliProtokNaPrognozama(t *testing.T) {
	if got := uVelicini(map[string]float64{"protok": 0.35}, "protok"); got != "0,35" {
		t.Errorf("uVelicini(0.35) = %q, želi 0,35", got)
	}
	if got := uVelicini(map[string]float64{"protok": 4.34}, "protok"); got != "4,3" {
		t.Errorf("uVelicini(4.34) = %q, želi 4,3", got)
	}
	if got := uVelicini(map[string]float64{"protok": 1234.6}, "protok"); got != "1.235" {
		t.Errorf("uVelicini(1234.6) = %q, želi 1.235", got)
	}
	if got := uVelicini(map[string]float64{"protok": 0.004}, "protok"); got != "0" {
		t.Errorf("uVelicini(0.004) = %q, želi 0", got)
	}

	h := &PrognozeHandler{}
	letve := h.opisiLetve(map[string]models.Station{}, []PregledLetve{{
		Letva: "potok",
		Sada:  map[string]float64{"vodostaj": 42, "protok": 0.28},
		Po: map[string]map[int]PregledVrijednost{
			"protok": {
				BliziDosezi[0]: {Vrijednost: 0.35, Dolje: 0.25, Gore: 0.45, BoljaOdPostojanosti: true},
			},
		},
	}})
	if len(letve) != 1 || letve[0].SadaQ != "0,28" || letve[0].Vrijednosti[0].Q != "0,35" || letve[0].Vrijednosti[0].QRaspon != "±0,10" {
		t.Errorf("opisiLetve mali protok: %+v", letve)
	}
	if g := rasponProtoka(0.35, 0.20, 0.60); g != "0,20 do 0,60" {
		t.Errorf("asimetričan mali raspon = %q, želi 0,20 do 0,60", g)
	}
	if g := rasponProtoka(1200, 1150, 1250); g != "±50" {
		t.Errorf("veliki raspon = %q, želi ±50", g)
	}
	if g := rasponProtoka(0.35, 0.40, 0.40); g != "" {
		t.Errorf("prazan raspon = %q, želi prazno", g)
	}
	if decimaleProtoka(0.04) != 2 || decimaleProtoka(5.3) != 1 || decimaleProtoka(150) != 0 {
		t.Errorf("decimaleProtoka neočekivano")
	}
}

// Sažetak (qS i Excel ćelije): mali protok ostaje broj i ne zaokružuje se na 0.
func TestMaliProtokUSazetku(t *testing.T) {
	if got := qS(0.35); got != "0,35" {
		t.Errorf("qS(0.35) = %q, želi 0,35", got)
	}
	if got := qS(4.34); got != "4,3" {
		t.Errorf("qS(4.34) = %q, želi 4,3", got)
	}
	if got := qS(1234.6); got != "1.235" {
		t.Errorf("qS(1234.6) = %q, želi 1.235", got)
	}
	if got := qS(0.004); got != "0" {
		t.Errorf("qS(0.004) = %q, želi 0", got)
	}

	// Excel Sažetak i list prognoze pišu mali protok kao broj (ne tekst) s
	// pravilnim zaokruživanjem.
	qSada, qDan := 0.35, 4.34
	cmSada, cmDan := 50.0, 62.0
	data := PrognozePageData{
		Izdano:    "15.5.2026. u 07:00",
		IzdanoSat: time.Date(2026, 5, 15, 7, 0, 0, 0, models.Zagreb).Unix() / 3600,
		Dani:      []string{"sub 16. 5."},
		Tablice: []TablicaPrognoza{{
			Naslov: "Vuka",
			Letve: []LetvaPrognoze{{
				Kod:        "vuka",
				Naziv:      "Vuka",
				Racuna:     "vodostaj",
				ImaTermina: true,
				SadaCmV:    &cmSada,
				SadaQV:     &qSada,
				Dani: []CelijaDana{{
					Naslov: "sub 16. 5.",
					CmV:    &cmDan,
					QV:     &qDan,
					Dnevna: true,
				}},
			}},
		}},
	}
	k := &xlsxw.Knjiga{}
	(&PrognozeHandler{}).listSazetka(context.Background(), k, ZaglavljeIzvoza{Datum: time.Date(2026, 5, 15, 7, 0, 0, 0, time.UTC)}, data)
	listPrognoze(k, ZaglavljeIzvoza{Datum: time.Date(2026, 5, 15, 7, 0, 0, 0, time.UTC)}, data, data.Tablice[0])
	var buf bytes.Buffer
	if err := k.Zapisi(&buf); err != nil {
		t.Fatal(err)
	}
	zr, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatal(err)
	}
	xmlList := func(ime string) string {
		for _, f := range zr.File {
			if f.Name == ime {
				rc, err := f.Open()
				if err != nil {
					t.Fatal(err)
				}
				b, err := io.ReadAll(rc)
				rc.Close()
				if err != nil {
					t.Fatal(err)
				}
				return string(b)
			}
		}
		return ""
	}
	for _, list := range []string{"xl/worksheets/sheet1.xml", "xl/worksheets/sheet2.xml"} {
		s := xmlList(list)
		if !strings.Contains(s, "<v>0.35</v>") || !strings.Contains(s, "<v>4.3</v>") {
			t.Errorf("%s nema brojčane male protoke 0.35 i 4.3: %s", list, s)
		}
	}
}

// Pregled arhive na stranici historijata pokazuje mali protok po pravilu
// protoka (ne 0 ni 0,0).
func TestMaliProtokUPregleduArhive(t *testing.T) {
	kad := time.Date(2025, 7, 10, 6, 0, 0, 0, time.UTC)
	html := iscrtaj(t, "station_history.html", StationPageData{
		CurrentUser: &models.User{FullName: "Pero"},
		Permissions: &models.UserPermissions{IsGlobalAdmin: true},
		Station:     models.Station{ID: uuid.New(), Name: "Potok Primjer", Code: "potok"},
		ArhivaPogled: ArhivaPogled{
			ArhVelicine: []string{"protok"},
			ArhVelicina: "protok",
			ArhJedinica: "m³/s",
			ArhKorak:    "dnevni",
			ArhGodina:   2025,
			ArhGodine:   []int{2025},
			ArhSazetak: []models.SazetakVelicine{
				{Velicina: "protok", Od: "2020-01-01", Do: "2025-12-31", Srednjak: 0.35, Max: 4.34, MaxNa: "2024-05-01", Min: 0.04, MinNa: "2022-08-12"},
			},
			ArhNiz: []models.SpojenaVrijednost{
				{Kad: kad, Vrijednost: 0.04, Izvor: "dhmz", Vrsta: "srednjak", Ispravljeno: true, Izvorno: 0.03, Razlog: "provjera"},
			},
		},
	})
	for _, want := range []string{"0,35", "4,3", "0,04", "0,03"} {
		if !strings.Contains(html, want) {
			t.Errorf("pregled arhive nema %q", want)
		}
	}
}

// Graf protoka prikazuje mali protok s decimalama i na točkama i na osi,
// dok veliki protok na osi ne smije dobiti decimale.
func TestGrafMalogIVelikogProtoka(t *testing.T) {
	poc := time.Date(2025, 7, 1, 0, 0, 0, 0, time.UTC)
	niz := func(v ...float64) []models.SpojenaVrijednost {
		out := make([]models.SpojenaVrijednost, len(v))
		for i, x := range v {
			out[i] = models.SpojenaVrijednost{Kad: poc.AddDate(0, 0, i), Vrijednost: x}
		}
		return out
	}

	mali := crtajNiz(niz(0.02, 0.05, 0.08), "protok", &models.Station{Name: "Potok"}, nil)
	if mali == nil {
		t.Fatal("graf malog protoka je nil")
	}
	if mali.Points[1].Oznaka != "0,05 m³/s" {
		t.Errorf("oznaka malog protoka = %q, želi 0,05 m³/s", mali.Points[1].Oznaka)
	}
	imaDec := false
	for _, tk := range mali.YTicks {
		if strings.Contains(tk.Label, ",") {
			imaDec = true
		}
	}
	if !imaDec {
		t.Errorf("os grafa malog protoka nema decimale: %+v", mali.YTicks)
	}

	veliki := crtajNiz(niz(1200, 1850, 2400), "protok", &models.Station{Name: "Dunav"}, nil)
	if veliki == nil {
		t.Fatal("graf velikog protoka je nil")
	}
	if veliki.Points[1].Oznaka != "1.850 m³/s" {
		t.Errorf("oznaka velikog protoka = %q, želi 1.850 m³/s", veliki.Points[1].Oznaka)
	}
	for _, tk := range veliki.YTicks {
		if strings.Contains(tk.Label, ",") {
			t.Errorf("os grafa velikog protoka dobila je decimalu: %q", tk.Label)
		}
	}

	// Stalni mali protok i prognoza malog protoka s pojasom.
	prog := &PrognozaNiza{
		Izdano: poc.AddDate(0, 0, 2),
		Udio:   70,
		Tocke: []TockaPrognoze{
			{Kad: poc.AddDate(0, 0, 3), Vrijednost: 0.35, Dolje: 0.25, Gore: 0.45},
			{Kad: poc.AddDate(0, 0, 4), Vrijednost: 0.35, Dolje: 0.35, Gore: 0.35},
		},
	}
	sProg := crtajNizSPrognozomPriblizeno(niz(0.35, 0.35, 0.35), "protok", &models.Station{Name: "Potok"}, nil, prog, false)
	if sProg == nil || !strings.Contains(sProg.PrognozaTocke, "0,35 m³/s (0,25 do 0,45)") {
		t.Errorf("prognoza malog protoka na grafu: %q", sProg.PrognozaTocke)
	}
	if _, _, k := graniceOsiVelicine(0.35, 0.35, "protok", nil); k <= 0 {
		t.Errorf("graniceOsiVelicine za stalni mali protok: korak=%v", k)
	}
}

// Izvoz arhive u CSV i povrat ispravaka (oba smjera):
// - mali protok se izvozi kao broj s 2 decimale (ne 0),
// - nepromijenjena datoteka vraćena u program ne prijavljuje izmjenu,
// - stara datoteka izvezena s cijelim brojevima ne gazi točnu vrijednost,
// - stvarni ispravak uredno se prepoznaje.
func TestArhivaCSVMaliProtokObaSmjera(t *testing.T) {
	if dec := decimalaVelicine("protok"); dec != 2 {
		t.Fatalf("decimalaVelicine(protok) = %d, želi 2", dec)
	}
	p := noviPosluziteljOcitanja(t)
	kad1 := time.Date(2024, 6, 1, 7, 0, 0, 0, models.Zagreb).UTC()
	kad2 := time.Date(2024, 6, 2, 7, 0, 0, 0, models.Zagreb).UTC()
	kad3 := time.Date(2024, 6, 3, 7, 0, 0, 0, models.Zagreb).UTC()
	a := arhivaBrojki(t, nil,
		spojArhive("primjerovo", "protok", "dnevni", kad1, 0.346, "dhmz", 1),
		spojArhive("primjerovo", "protok", "dnevni", kad2, 4.34, "dhmz", 1),
		spojArhive("primjerovo", "protok", "dnevni", kad3, 231.4, "dhmz", 1),
	)
	p.s.SetArhiva(a)

	// 1. Izvoz u CSV: mali protok je broj s 2 decimale, ne 0 ni tekst.
	w := p.posalji("dežurni", http.MethodGet, "/readings/station/"+p.letva.ID.String()+"/izvoz.csv?god=2024&v=protok&korak=dnevni", nil, "")
	if w.Code != http.StatusOK {
		t.Fatalf("izvoz status = %d", w.Code)
	}
	izvezeno := w.Body.Bytes()
	redciCSV := citajCSV(t, string(izvezeno))
	if len(redciCSV) != 4 || redciCSV[1][1] != "0,35" || redciCSV[2][1] != "4,34" || redciCSV[3][1] != "231,40" {
		t.Fatalf("izvezeni CSV protoka: %q", redciCSV)
	}

	postojece := map[int64]models.SpojenaVrijednost{
		kad1.Unix(): {Kad: kad1, Vrijednost: 0.346, Izvor: "dhmz"},
		kad2.Unix(): {Kad: kad2, Vrijednost: 4.34, Izvor: "dhmz"},
		kad3.Unix(): {Kad: kad3, Vrijednost: 231.4, Izvor: "dhmz"},
	}

	// 2. Nepromijenjena izvezena datoteka vraćena u program -> 0 promjena.
	redci, err := citajIspravke(izvezeno, postojece, decimalaVelicine("protok"))
	if err != nil || len(redci) != 0 {
		t.Errorf("nepromijenjena datoteka: %+v, err=%v", redci, err)
	}

	// 3. Datoteka u kojoj su izvezene vrijednosti prepisane u stupac ispravak -> 0 promjena.
	prepisano := "\ufeffvrijeme;protok_m3s;izvor;tocnost;ispravak;razlog\n" +
		"2024-06-01 07:00:00;0,35;dhmz;1;0,35;isto\n" +
		"2024-06-02 07:00:00;4,34;dhmz;1;4,34;isto\n" +
		"2024-06-03 07:00:00;231,40;dhmz;1;231,40;isto\n"
	redci, err = citajIspravke([]byte(prepisano), postojece, decimalaVelicine("protok"))
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range redci {
		if r.Promjena() {
			t.Errorf("prepisana nepromijenjena vrijednost prijavila promjenu: %+v", r)
		}
	}

	// 4. Stara datoteka izvezena s cijelim brojevima (0, 4, 231) ne smije pregaziti točne (0.346, 4.34, 231.4).
	stara := "\ufeffvrijeme;protok_m3s;izvor;tocnost;ispravak;razlog\n" +
		"2024-06-01 07:00:00;0;dhmz;1;0;stara\n" +
		"2024-06-02 07:00:00;4;dhmz;1;4;stara\n" +
		"2024-06-03 07:00:00;231;dhmz;1;231;stara\n"
	redci, err = citajIspravke([]byte(stara), postojece, decimalaVelicine("protok"))
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range redci {
		if r.Promjena() {
			t.Errorf("stara datoteka s cijelim brojevima pregazila bi točnu vrijednost: %+v", r)
		}
	}

	// 5. Namjerna izmjena u novoj (4,34 -> 4) i staroj (4 -> 4,55) datoteci jest promjena.
	namjerno := "\ufeffvrijeme;protok_m3s;izvor;tocnost;ispravak;razlog\n" +
		"2024-06-01 07:00:00;0,35;dhmz;1;0,42;nova krivulja\n" +
		"2024-06-02 07:00:00;4,34;dhmz;1;4;korekcija\n" +
		"2024-06-03 07:00:00;231;dhmz;1;235,5;mjerenje\n"
	redci, err = citajIspravke([]byte(namjerno), postojece, decimalaVelicine("protok"))
	if err != nil || len(redci) != 3 {
		t.Fatalf("namjerne izmjene: %+v, err=%v", redci, err)
	}
	for _, r := range redci {
		if !r.Promjena() {
			t.Errorf("stvarna izmjena nije prepoznata: %+v", r)
		}
	}
}

// Excel letve: u historijatu mali protok nije 0,0, a u očitanjima ostaje broj
// zaokružen po pravilu protoka (ne tekst).
func TestMaliProtokUExceluLetve(t *testing.T) {
	// Historijat: Niz mjerenja
	izH := probnoIzvjesce(t)
	izH.Dio = izvjesceHistorijat
	izH.Sazetak = []models.SazetakVelicine{{
		Velicina: "protok", Od: "2020-01-01", Do: "2025-12-31",
		Zapisa: 1000, Srednjak: 0.35, Min: 0.04, MinNa: "2022-08-12", Max: 4.34, MaxNa: "2024-05-01",
	}}
	sH := tekstKnjigeLetve(t, izH)
	for _, want := range []string{"0,35", "0,04", "4,3"} {
		if !strings.Contains(sH, want) {
			t.Errorf("Excel historijata nema %q", want)
		}
	}

	// Isto piše i izvješće u Wordu.
	if tekst := dokumentXML(t, izH); !strings.Contains(tekst, "0,04 (") || !strings.Contains(tekst, "4,3 (") {
		t.Error("izvješće u Wordu nema mali protok s decimalama")
	}

	// Očitanja: protok u ćeliji je broj točno kako je izmjeren, jer se s njim
	// dalje računa; na dvije decimale ga samo prikazuje oblik ćelije.
	izO := probnoIzvjesce(t)
	izO.Dio = izvjesceOcitanja
	cm := 50
	qMali := 0.043
	qSred := 4.34
	qVel := 1234.6
	kad := time.Date(2026, 9, 8, 7, 0, 0, 0, models.Zagreb)
	izO.Ocitanja = []models.Reading{
		{MeasuredAt: kad, LevelCm: &cm, FlowM3s: &qMali, Source: models.ReadingSourceManual},
		{MeasuredAt: kad.Add(time.Hour), LevelCm: &cm, FlowM3s: &qSred, Source: models.ReadingSourceManual},
		{MeasuredAt: kad.Add(2 * time.Hour), LevelCm: &cm, FlowM3s: &qVel, Source: models.ReadingSourceManual},
	}
	var buf bytes.Buffer
	if err := KnjigaLetve(izO, ZaglavljeIzvoza{Organizacija: "HV"}).Zapisi(&buf); err != nil {
		t.Fatal(err)
	}
	zr, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatal(err)
	}
	var sheet string
	for _, f := range zr.File {
		if f.Name == "xl/worksheets/sheet1.xml" {
			rc, err := f.Open()
			if err != nil {
				t.Fatal(err)
			}
			b, err := io.ReadAll(rc)
			rc.Close()
			if err != nil {
				t.Fatal(err)
			}
			sheet = string(b)
		}
	}
	for _, want := range []string{"<v>0.043</v>", "<v>4.34</v>", "<v>1234.6</v>"} {
		if !strings.Contains(sheet, want) {
			t.Errorf("Excel očitanja nema brojčani protok %s", want)
		}
	}
}

// Prepisana izvezena vrijednost nije ispravak, a točnija od nje jest.
func TestImaStvarnePromjene(t *testing.T) {
	for _, p := range []struct {
		staro, novo float64
		dec         int
		izvezeno    float64
		ima, zeli   bool
	}{
		{0.346, 0.35, 2, 0.35, true, false},
		{0.125, 0.12, 2, 0.12, true, false}, // u datoteci je zaokruženo na paran broj
		{2.675, 2.67, 2, 2.67, true, false},
		{0.03, 0.034, 2, 0.03, true, true}, // točniji broj od izvezenog
		{0.346, 0.346, 2, 0, false, false},
		{4.34, 4, 2, 4, true, false},   // stara datoteka s cijelim brojevima
		{4.34, 4, 2, 4.34, true, true}, // namjerno upisan cijeli broj
		{4.34, 4, 2, 0, false, true},
		{676, 681, 0, 676, true, true},
		{676.4, 676, 0, 676, true, false},
	} {
		if got := imaStvarnePromjene(p.staro, p.novo, p.dec, p.izvezeno, p.ima); got != p.zeli {
			t.Errorf("%v → %v (izvezeno %v): %v, želi %v", p.staro, p.novo, p.izvezeno, got, p.zeli)
		}
	}
}
