package web

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
	"gocop/internal/service"
)

// letvaJezerce je letva izmišljene akumulacije Jezerce; nula je kota nule u m
// n. J. m., 0 kad je nema
func letvaJezerce(t *testing.T, o *okolinaPrava, nula float64) *models.Station {
	t.Helper()
	st := &models.Station{ID: uuid.New(), Code: "jezerce-" + uuid.NewString()[:8], Name: "Jezerce", Watercourse: "Primjerica",
		AkumulacijaRetencija: true, ZeroDatumSystem: models.ZeroDatumSystemOld}
	if nula != 0 {
		st.ZeroDatum = &nula
	}
	if err := o.stanice.CreateStation(t.Context(), st); err != nil {
		t.Fatal(err)
	}
	if _, err := o.baza.Exec(`INSERT INTO section_stations (id, section_code, station_id, created_at) VALUES (?, 'P.1.1', ?, ?)`,
		uuid.NewString(), st.ID.String(), time.Now()); err != nil {
		t.Fatal(err)
	}
	return st
}

// upisiObrascem šalje obrazac očitanja i vraća adresu na koju je program
// preusmjerio, i njezin upit
func (o *okolinaPrava) upisiObrascem(t *testing.T, polja url.Values) (string, url.Values) {
	t.Helper()
	posalji := o.h.HandleCreate
	if polja.Has("id") {
		posalji = o.h.HandleUpdate
	}
	r := httptest.NewRequest(http.MethodPost, "/readings", strings.NewReader(polja.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	posalji(w, zahtjevSKorisnikom(r, o.pero, o.peroOvl))
	if w.Code != http.StatusSeeOther {
		t.Fatalf("obrazac: %d %s", w.Code, w.Body.String())
	}
	u, err := url.Parse(w.Header().Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	return u.String(), u.Query()
}

func (o *okolinaPrava) obrazac(t *testing.T, adresa string) string {
	t.Helper()
	r := httptest.NewRequest(http.MethodGet, adresa, nil)
	if _, id, ima := strings.Cut(r.URL.Path, "/readings/edit/"); ima {
		r.SetPathValue("id", id)
	}
	w := httptest.NewRecorder()
	o.h.ShowForm(w, zahtjevSKorisnikom(r, o.pero, o.peroOvl))
	if w.Code != http.StatusOK {
		t.Fatalf("%s: %d %s", adresa, w.Code, w.Body.String())
	}
	return w.Body.String()
}

func ocitanjeJezerca(st *models.Station, kad, vodostaj, jedinica string) url.Values {
	return url.Values{"station_id": {st.ID.String()}, "measured_at": {kad}, "level_cm": {vodostaj}, "jedinica": {jedinica}, "source": {"RUČNO"}}
}

const (
	odabranoCm = `name="jedinica" value="cm" checked`
	odabranoM  = `name="jedinica" value="m" checked`
)

// Na akumulaciji s nulom vodostaj se upiše u cm ili kao kota, na letvi je u
// cm, a obrazac idući put ponudi istu jedinicu. Obična letva izbora nema.
func TestObrazacVodostajKaoKota(t *testing.T) {
	o := novaOkolinaPrava(t)
	st := letvaJezerce(t, o, 210)
	novo := "/readings/new?station=" + st.ID.String()

	prazan := o.obrazac(t, novo)
	for _, s := range []string{odabranoCm, `name="jedinica" value="m">`, `data-nula="21000"`, "m n. J. m.", "cm na letvi"} {
		if !strings.Contains(prazan, s) {
			t.Errorf("novi obrazac nema %q", s)
		}
	}
	if obican := o.obrazac(t, "/readings/new?station="+o.st.ID.String()); strings.Contains(obican, `name="jedinica"`) || !strings.Contains(obican, "Vodostaj (cm)") {
		t.Error("obična letva mora imati polje u cm, bez izbora jedinice")
	}

	if adresa, q := o.upisiObrascem(t, ocitanjeJezerca(st, "2026-06-01T07:00", "216,38", "m")); q.Get("error") != "" {
		t.Fatalf("kota: %s", adresa)
	}
	rd := zadnjeOcitanjeLetve(t, o, st)
	if rd.LevelCm == nil || *rd.LevelCm != 638 || rd.Jedinica != models.JedinicaM {
		t.Fatalf("spremljeno %v, jedinica %q; treba 638 cm upisano kao kota", rd.LevelCm, rd.Jedinica)
	}
	if s := o.obrazac(t, novo); !strings.Contains(s, odabranoM) {
		t.Error("idući put mora biti ponuđena kota")
	}
	ispravak := o.obrazac(t, "/readings/edit/"+rd.ID.String())
	for _, s := range []string{odabranoM, `value="216,38"`, "= 638 cm na letvi"} {
		if !strings.Contains(ispravak, s) {
			t.Errorf("obrazac za ispravak nema %q", s)
		}
	}

	// ispravak u centimetrima, pa nova jedinica vrijedi i za idući upis
	polja := ocitanjeJezerca(st, "2026-06-01T07:00", "640", "cm")
	polja.Set("id", rd.ID.String())
	if adresa, q := o.upisiObrascem(t, polja); q.Get("error") != "" {
		t.Fatalf("ispravak: %s", adresa)
	}
	if rd = zadnjeOcitanjeLetve(t, o, st); *rd.LevelCm != 640 || rd.Jedinica != models.JedinicaCm {
		t.Errorf("nakon ispravka %d, jedinica %q", *rd.LevelCm, rd.Jedinica)
	}
	if s := o.obrazac(t, novo); !strings.Contains(s, odabranoCm) {
		t.Error("poslije upisa u cm mora biti ponuđen cm")
	}
}

// Kota upisana dok letva ima nulu ostaje upisana kota i kad se nula poslije
// ispravi: mijenja se samo vodostaj na letvi. Izmjena napomene ne mijenja ni
// kotu ni jedinicu.
func TestUpisanaKotaPoslijeIspravkaNule(t *testing.T) {
	o := novaOkolinaPrava(t)
	st := letvaJezerce(t, o, 210)
	if adresa, q := o.upisiObrascem(t, ocitanjeJezerca(st, "2026-06-01T07:00", "216,38", "m")); q.Get("error") != "" {
		t.Fatal(adresa)
	}
	provjeri := func(opis string, naLetvi int) {
		t.Helper()
		rd := zadnjeOcitanjeLetve(t, o, st)
		if *rd.LevelCm != naLetvi || *rd.ZaKnjigu().LevelCm != 21638 || rd.Jedinica != models.JedinicaM {
			t.Errorf("%s: na letvi %d, upisano %d, jedinica %q; treba %d i 21638", opis, *rd.LevelCm, *rd.ZaKnjigu().LevelCm, rd.Jedinica, naLetvi)
		}
		if s := o.obrazac(t, "/readings/edit/"+rd.ID.String()); !strings.Contains(s, odabranoM) || !strings.Contains(s, `value="216,38"`) {
			t.Errorf("%s: u polju ne piše upisana kota", opis)
		}
	}
	provjeri("upis", 638)
	bezVodostaja := url.Values{"id": {zadnjeOcitanjeLetve(t, o, st).ID.String()}, "measured_at": {"2026-06-01T07:00"}, "note": {"led uz obalu"}, "source": {"RUČNO"}}
	if adresa, q := o.upisiObrascem(t, bezVodostaja); q.Get("error") != "" {
		t.Fatal(adresa)
	}
	provjeri("samo napomena", 638)
	nula := 210.5
	st.ZeroDatum = &nula
	if err := o.stanice.UpdateStation(t.Context(), st); err != nil {
		t.Fatal(err)
	}
	provjeri("ispravljena nula", 588)
	cijeli := ocitanjeJezerca(st, "2026-06-01T07:00", "216,38", "m")
	cijeli.Set("id", bezVodostaja.Get("id"))
	cijeli.Set("note", "led se otopio")
	if adresa, q := o.upisiObrascem(t, cijeli); q.Get("error") != "" {
		t.Fatal(adresa)
	}
	provjeri("napomena poslije ispravljene nule", 588)
}

func zadnjeOcitanjeLetve(t *testing.T, o *okolinaPrava, st *models.Station) models.Reading {
	t.Helper()
	var id string
	if err := o.baza.QueryRow(`SELECT id FROM readings WHERE station_id = ? ORDER BY measured_at DESC LIMIT 1`, st.ID.String()).Scan(&id); err != nil {
		t.Fatal(err)
	}
	rd, err := o.ocitanja.Get(t.Context(), uuid.MustParse(id))
	if err != nil || rd == nil {
		t.Fatalf("očitanje %s: %v", id, err)
	}
	return *rd
}

// Zaboravljena jedinica zaustavi upis s porukom, a upisano i odabrano ostaju
// u obrascu i bez skripte, i u novom očitanju i u ispravku
func TestObrazacZaboravljenaJedinica(t *testing.T) {
	o := novaOkolinaPrava(t)
	st := letvaJezerce(t, o, 210)
	for _, c := range []struct{ vodostaj, jedinica, poruka, odabrano string }{
		{"216,38", "cm", "216,38 cm izgleda kao kota vode.", odabranoCm},
		{"638", "m", "kota 638 m n. J. m. je izvan raspona", odabranoM},
		{"230", "m", "Ako je to kota vode, upiši 230,00.", odabranoM},
		{"21638", "cm", "21638 cm izgleda kao kota vode.", odabranoCm},
	} {
		adresa, q := o.upisiObrascem(t, ocitanjeJezerca(st, "2026-06-01T07:00", c.vodostaj, c.jedinica))
		if !strings.Contains(q.Get("error"), c.poruka) {
			t.Errorf("%s %s: poruka %q, a treba %q", c.vodostaj, c.jedinica, q.Get("error"), c.poruka)
		}
		if s := o.obrazac(t, adresa); !strings.Contains(s, `value="`+c.vodostaj+`"`) || !strings.Contains(s, c.odabrano) {
			t.Errorf("%s %s: upisano nije ostalo u obrascu", c.vodostaj, c.jedinica)
		}
	}
	var n int
	if err := o.baza.QueryRow(`SELECT COUNT(*) FROM readings WHERE station_id = ?`, st.ID.String()).Scan(&n); err != nil || n != 0 {
		t.Fatalf("spremljeno %d očitanja, %v", n, err)
	}

	if adresa, q := o.upisiObrascem(t, ocitanjeJezerca(st, "2026-06-01T07:00", "638", "cm")); q.Get("error") != "" {
		t.Fatal(adresa)
	}
	polja := ocitanjeJezerca(st, "2026-06-01T07:00", "216,40", "cm")
	polja.Set("id", zadnjeOcitanjeLetve(t, o, st).ID.String())
	adresa, q := o.upisiObrascem(t, polja)
	if !strings.Contains(q.Get("error"), "216,40 cm izgleda kao kota vode.") {
		t.Errorf("ispravak: %q", q.Get("error"))
	}
	if s := o.obrazac(t, adresa); !strings.Contains(s, `value="216,40"`) {
		t.Error("ispravak: upisano nije ostalo u obrascu")
	}
}

// Akumulacija bez kote nule prima samo kotu. Očitanje upisano u cm prije
// uključene kvačice i dalje se ispravlja u cm.
func TestObrazacAkumulacijaBezNule(t *testing.T) {
	o := novaOkolinaPrava(t)
	st := letvaJezerce(t, o, 0)
	s := o.obrazac(t, "/readings/new?station="+st.ID.String())
	if !strings.Contains(s, `type="hidden" name="jedinica" value="m"`) || !strings.Contains(s, "Vodostaj (m n. J. m.)") || !strings.Contains(s, "Letva nema kotu nule.") {
		t.Error("obrazac mora tražiti kotu i reći da letva nema kotu nule")
	}
	if strings.Contains(s, `data-predznak-za="level_cm"`) {
		t.Error("kota nije negativna, pa gumb za predznak ne treba")
	}
	if adresa, q := o.upisiObrascem(t, ocitanjeJezerca(st, "2026-06-01T07:00", "216,38", "m")); q.Get("error") != "" {
		t.Fatal(adresa)
	}
	if rd := zadnjeOcitanjeLetve(t, o, st); *rd.LevelCm != 21638 {
		t.Errorf("spremljeno %d, a bez nule treba 21638", *rd.LevelCm)
	}
	if _, q := o.upisiObrascem(t, ocitanjeJezerca(st, "2026-06-01T08:00", "638", "cm")); !strings.Contains(q.Get("error"), "vodostaj se upisuje kao kota") {
		t.Errorf("cm na letvi bez nule: %q", q.Get("error"))
	}

	cm := 412
	staro := models.Reading{ID: uuid.New(), StationID: st.ID.String(), MeasuredAt: time.Date(2026, 6, 2, 5, 0, 0, 0, time.UTC),
		LevelCm: &cm, Source: models.ReadingSourceManual, UserID: o.pero.ID.String()}
	if err := o.ocitanja.Create(t.Context(), &staro); err != nil {
		t.Fatal(err)
	}
	if s := o.obrazac(t, "/readings/edit/"+staro.ID.String()); !strings.Contains(s, odabranoCm) || !strings.Contains(s, `value="412"`) {
		t.Error("staro očitanje u cm mora se otvoriti u cm")
	}
	polja := ocitanjeJezerca(st, "2026-06-02T07:00", "415", "cm")
	polja.Set("id", staro.ID.String())
	if adresa, q := o.upisiObrascem(t, polja); q.Get("error") != "" {
		t.Fatal(adresa)
	}
	if rd := zadnjeOcitanjeLetve(t, o, st); *rd.LevelCm != 415 {
		t.Errorf("nakon ispravka %d", *rd.LevelCm)
	}
}

// Isti vodostaj upisan jednom kao kota, a jednom u cm isto je očitanje: isti
// obrazac ne upiše ga dvaput, a drugi obrazac ne javlja da za tu minutu
// postoji drukčije očitanje. Centimetar razlike javi.
func TestIstoOcitanjeKotaICm(t *testing.T) {
	o := novaOkolinaPrava(t)
	st := letvaJezerce(t, o, 210)
	kota, cm := ocitanjeJezerca(st, "2026-06-01T07:00", "216,38", "m"), ocitanjeJezerca(st, "2026-06-01T07:00", "638", "cm")
	oznaka := uuid.NewString()
	kota.Set("oznaka_obrasca", oznaka)
	cm.Set("oznaka_obrasca", oznaka)
	for i, c := range []struct {
		polja  url.Values
		poruka string
	}{
		{kota, "Očitanje je upisano."},
		{cm, "Očitanje je već upisano."},
		{ocitanjeJezerca(st, "2026-06-01T07:00", "638", "cm"), "Očitanje je upisano."},
		{ocitanjeJezerca(st, "2026-06-01T07:00", "216,39", "m"), "Za to vrijeme već postoji ručno očitanje (638 cm"},
	} {
		adresa, q := o.upisiObrascem(t, c.polja)
		if p := q.Get("success"); p != c.poruka && (i < 3 || !strings.Contains(p, c.poruka)) {
			t.Errorf("%d. upis: %s, a treba %q", i+1, adresa, c.poruka)
		}
	}
}

// Ispust jezera ima gore letvu bez kote nule, a dolje običnu. Kota upisana na
// objektu sprema se na letvu jezera, a na običnoj letvi kota ne prolazi.
func TestObrazacObjektaKaoKota(t *testing.T) {
	o := novaOkolinaPrava(t)
	jezero := letvaJezerce(t, o, 0)
	ispust := &models.Structure{ID: uuid.New(), Name: "Ispust Jezerce", Kind: models.StructureKindSluice, AreaID: 1, SectorID: "P",
		StationID: jezero.ID.String(), StationDownID: o.st.ID.String()}
	if err := repository.NewStructureRepository(o.baza, ledger.New(o.baza, "test")).CreateStructure(t.Context(), ispust); err != nil {
		t.Fatal(err)
	}
	s := o.obrazac(t, "/readings/new?structure="+ispust.ID.String())
	if !strings.Contains(s, "Uzvodni vodostaj (m n. J. m.)") || !strings.Contains(s, "Nizvodni vodostaj (cm)") || strings.Contains(s, `name="jedinica2"`) {
		t.Error("kota se bira samo na letvi jezera")
	}
	polja := url.Values{"structure_id": {ispust.ID.String()}, "measured_at": {"2026-06-01T07:00"}, "source": {"RUČNO"},
		"level_cm": {"216,38"}, "jedinica": {"m"}, "level2_cm": {"145"}}
	if adresa, q := o.upisiObrascem(t, polja); q.Get("error") != "" {
		t.Fatal(adresa)
	}
	if rd := zadnjeOcitanjeLetve(t, o, jezero); *rd.LevelCm != 21638 || rd.Jedinica != models.JedinicaM {
		t.Errorf("na letvi jezera %d, jedinica %q", *rd.LevelCm, rd.Jedinica)
	}
	polja.Set("measured_at", "2026-06-01T08:00")
	polja.Set("level2_cm", "21638")
	if _, q := o.upisiObrascem(t, polja); !strings.Contains(q.Get("error"), "izvan raspona") {
		t.Errorf("kota na običnoj letvi: %v", q)
	}
}

// Letva bez kote nule kojoj se makne kvačica akumulacije i dalje ima stara
// očitanja s kotom. Napomena se uz njih može dopisati, i obrascem i iz
// datoteke, a kota ostaje kakva je upisana. Nova kota se ne prima.
func TestIspravakKotePoslijeMaknuteKvacice(t *testing.T) {
	o := novaOkolinaPrava(t)
	st := letvaJezerce(t, o, 0)
	if adresa, q := o.upisiObrascem(t, ocitanjeJezerca(st, "2026-06-01T07:00", "216,38", "m")); q.Get("error") != "" {
		t.Fatal(adresa)
	}
	st.AkumulacijaRetencija = false
	if err := o.stanice.UpdateStation(t.Context(), st); err != nil {
		t.Fatal(err)
	}
	rd := zadnjeOcitanjeLetve(t, o, st)
	if s := o.obrazac(t, "/readings/edit/"+rd.ID.String()); !strings.Contains(s, `value="21638"`) || strings.Contains(s, `name="jedinica"`) {
		t.Fatal("obrazac obične letve mora imati broj u cm, bez izbora jedinice")
	}
	polja := ocitanjeJezerca(st, "2026-06-01T07:00", "21638", "")
	polja.Del("jedinica")
	polja.Set("id", rd.ID.String())
	polja.Set("note", "dopuna")
	if _, q := o.upisiObrascem(t, polja); q.Get("error") != "" {
		t.Errorf("napomena uz nepromijenjen vodostaj: %s", q.Get("error"))
	}
	nakon := zadnjeOcitanjeLetve(t, o, st)
	if nakon.Note != "dopuna" || *nakon.LevelCm != 21638 || nakon.KotaCm == nil || *nakon.KotaCm != 21638 || nakon.Jedinica != models.JedinicaM {
		t.Errorf("poslije dopune: %+v", nakon)
	}

	izDatoteke := func(cm int) string {
		novo := nakon
		novo.LevelCm, novo.Note = &cm, "iz datoteke"
		redci := []RedakOcitanja{{Staro: nakon, Novo: novo, Izmjene: razlike(nakon, novo)}}
		oznaciIzvanRasponaIspravaka(redci, service.LetveOcitanja{st}, time.Now())
		return redci[0].Greska
	}
	if g := izDatoteke(21638); g != "" {
		t.Errorf("napomena iz datoteke: %s", g)
	}
	if g := izDatoteke(21640); !strings.Contains(g, "21640 cm je izvan raspona") {
		t.Errorf("nova kota iz datoteke: %q", g)
	}
	polja.Set("level_cm", "21640")
	if _, q := o.upisiObrascem(t, polja); !strings.Contains(q.Get("error"), "21640 cm je izvan raspona") {
		t.Errorf("nova kota na običnoj letvi: %v", q)
	}
	polja.Set("level_cm", "140")
	if _, q := o.upisiObrascem(t, polja); q.Get("error") != "" {
		t.Errorf("centimetri umjesto kote: %v", q)
	}
	if nakon = zadnjeOcitanjeLetve(t, o, st); *nakon.LevelCm != 140 || nakon.KotaCm != nil {
		t.Errorf("poslije ispravka u cm: %+v", nakon)
	}
}

// zalijepi šalje ispis u pregled skupnog unosa i vraća stranicu pregleda
func (o *okolinaPrava) zalijepi(st *models.Station, ispis, jedinica string) string {
	return naLetvi(o.h.HandleZalijepiPregled, obicniObrazac("/", url.Values{"tekst": {ispis}, "jedinica": {jedinica}}.Encode()),
		st.ID.String(), o.pero, o.peroOvl).html
}

// Skupni unos na akumulaciji: jedinica se bira za cijeli ispis, pregled pokaže
// i vodostaj iz ispisa i vodostaj na letvi, a upisuje se kota iz ispisa. Isti vodostaj već upisan u cm
// prepozna se i kad je u ispisu kota.
func TestSkupniUnosKaoKota(t *testing.T) {
	o := novaOkolinaPrava(t)
	st := letvaJezerce(t, o, 210)
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.SetPathValue("id", st.ID.String())
	w := httptest.NewRecorder()
	o.h.ShowUvozIzvoz(w, zahtjevSKorisnikom(r, o.pero, o.peroOvl))
	if s := w.Body.String(); !strings.Contains(s, odabranoCm) || !strings.Contains(s, `name="jedinica" value="m">`) {
		t.Error("uz skupni unos mora stajati izbor jedinice")
	}

	if adresa, q := o.upisiObrascem(t, ocitanjeJezerca(st, "2026-06-01T07:00", "638", "cm")); q.Get("error") != "" {
		t.Fatal(adresa)
	}
	ispis := "01.06.2026. 07 h  216,38\n01.06.2026. 08 h  216,40\n01.06.2026. 09 h  217\n01.06.2026. 10 h  640"
	s := o.zalijepi(st, ispis, "m")
	for _, x := range []string{"<strong>2</strong><span>nova</span>", "<strong>1</strong><span>već upisano</span>", "<strong>0</strong><span>s drugom vrijednošću</span>",
		"<strong>640 cm</strong>", "u ispisu 216,40 m n. J. m.", "<strong>700 cm</strong>", "kota 640 m n. J. m. je izvan raspona",
		`name="vrijednost" value="21640"`, `name="jedinica" value="m"`} {
		if !strings.Contains(s, x) {
			t.Errorf("pregled nema %q", x)
		}
	}
	if s := o.zalijepi(st, ispis, "cm"); !strings.Contains(s, "216,40 cm izgleda kao kota vode.") || !strings.Contains(s, "<strong>2</strong><span>ne upisuje se</span>") {
		t.Error("kota čitana kao cm mora se odbiti u pregledu")
	}

	potvrda := url.Values{"jedinica": {"m"}, "kad": {"2026-06-01T06:00:00Z"}, "vrijednost": {"21640"}, "podrijetlo": {"ispis"}}
	if _, p := naLetvi(o.h.HandleZalijepiPotvrda, obicniObrazac("/", potvrda.Encode()), st.ID.String(), o.pero, o.peroOvl).poruka(t, "success"); !strings.Contains(p, "Upisano 1 od 1") {
		t.Fatalf("potvrda: %q", p)
	}
	if rd := zadnjeOcitanjeLetve(t, o, st); *rd.LevelCm != 640 || *rd.ZaKnjigu().LevelCm != 21640 || rd.Jedinica != models.JedinicaM {
		t.Errorf("na letvi %d, upisano %d, jedinica %q", *rd.LevelCm, *rd.ZaKnjigu().LevelCm, rd.Jedinica)
	}
}

// Na akumulaciji bez kote nule skupni unos sprema kotu, a obična letva kotu i
// dalje ne prima
func TestSkupniUnosBezNule(t *testing.T) {
	o := novaOkolinaPrava(t)
	st := letvaJezerce(t, o, 0)
	s := o.zalijepi(st, "01.06.2026. 07 h  216,38\n01.06.2026. 08 h  638", "")
	for _, x := range []string{"<strong>216,38 m n. J. m.</strong>", `name="vrijednost" value="21638"`, `name="jedinica" value="m"`, "kota 638 m n. J. m. je izvan raspona"} {
		if !strings.Contains(s, x) {
			t.Errorf("pregled nema %q", x)
		}
	}
	potvrda := url.Values{"jedinica": {"m"}, "kad": {"2026-06-01T05:00:00Z"}, "vrijednost": {"21638"}, "podrijetlo": {"ispis"}}
	naLetvi(o.h.HandleZalijepiPotvrda, obicniObrazac("/", potvrda.Encode()), st.ID.String(), o.pero, o.peroOvl)
	if rd := zadnjeOcitanjeLetve(t, o, st); *rd.LevelCm != 21638 || rd.VodostajTekst() != "216,38 m n. J. m." {
		t.Errorf("spremljeno %d, piše %q", *rd.LevelCm, rd.VodostajTekst())
	}
	if s := o.zalijepi(o.st, "01.06.2026. 07 h  21638", "m"); !strings.Contains(s, "izvan razumnog raspona") {
		t.Error("obična letva ne smije primiti kotu")
	}
}

// U datoteci za ispravak vodostaji su u cm. Na letvi bez kote nule to su cm
// kote, pa se kota ispravlja kotom, a cm na letvi se ne primaju.
func TestIspravakIzDatotekeKota(t *testing.T) {
	nula := 210.0
	cm := func(v int) *int { return &v }
	bezNule := &models.Station{AkumulacijaRetencija: true}
	sNulom := &models.Station{AkumulacijaRetencija: true, ZeroDatum: &nula, ZeroDatumSystem: models.ZeroDatumSystemOld}
	kad := time.Date(2026, 6, 1, 5, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		opis               string
		st                 *models.Station
		staro, novo        int
		stara, jedinica, p string
		izmjena            string
	}{
		{"kota u kotu", bezNule, 21638, 21640, "m", "m", "", "216,40 m n. J. m."},
		{"kota u cm", bezNule, 21638, 640, "m", "", "letva nema kotu nule", ""},
		{"staro očitanje u cm", bezNule, 412, 415, "", "", "", "415 cm"},
		{"cm umjesto upisane kote", sNulom, 638, 640, "m", "cm", "", "640 cm"},
		{"cm s nulom", sNulom, 638, 640, "cm", "cm", "", "640 cm"},
		{"kota s nulom", sNulom, 638, 21640, "cm", "", "izgleda kao kota vode", ""},
		{"obična letva", &models.Station{}, 412, 21640, "", "", "izvan raspona", ""},
	} {
		staro := models.Reading{StationID: "x", MeasuredAt: kad, LevelCm: cm(c.staro), Jedinica: c.stara}
		if c.stara == models.JedinicaM {
			staro.KotaCm = cm(21638)
		}
		novo := staro
		novo.LevelCm = cm(c.novo)
		redci := []RedakOcitanja{{Staro: staro, Novo: novo, Izmjene: razlike(staro, novo)}}
		oznaciIzvanRasponaIspravaka(redci, service.LetveOcitanja{c.st}, kad.AddDate(0, 1, 0))
		red := redci[0]
		if c.p != "" {
			if !strings.Contains(red.Greska, c.p) {
				t.Errorf("%s: poruka %q, a treba %q", c.opis, red.Greska, c.p)
			}
			continue
		}
		if red.Greska != "" || red.Novo.Jedinica != c.jedinica || red.Izmjene[0].Novo != c.izmjena {
			t.Errorf("%s: greška %q, jedinica %q, izmjena %q", c.opis, red.Greska, red.Novo.Jedinica, red.Izmjene[0].Novo)
		}
	}
}

// Redak ispod polja u pregledniku kaže isto što i program
func TestDrugaJedinicaUNodeu(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("nema node")
	}
	nula := 210.0
	st := models.Station{AkumulacijaRetencija: true, ZeroDatum: &nula, ZeroDatumSystem: models.ZeroDatumSystemOld}
	kod := "const document = {addEventListener: () => {}};\n" + dioDatoteke(t, "../../web/static/js/brojevi.js", "", "function neispravnaPoljaBroja") +
		"\nconsole.log(JSON.stringify(process.argv.slice(1).map(v => drugaJedinica(...JSON.parse(v)))));"
	ulazi := [][]any{
		{"216,38", "m", 21000}, {"209.5", "m", 21000}, {"638", "cm", 21000}, {"−12", "cm", 21000}, {"1250", "cm", 21000},
		{"216,38", "m", nil}, {"", "cm", 21000},
		{"216,38", "cm", 21000}, {"21638", "cm", 21000}, {"12,5", "cm", 21000}, {"638", "m", 21000}, {"230", "m", 21000},
	}
	zeli := []string{
		st.DrugaJedinica(638, models.JedinicaM), st.DrugaJedinica(-50, models.JedinicaM), st.DrugaJedinica(638, models.JedinicaCm),
		st.DrugaJedinica(-12, models.JedinicaCm), st.DrugaJedinica(1250, models.JedinicaCm),
		"", "",
		"Ovo izgleda kao kota. Odaberi m n. J. m.", "Ovo izgleda kao kota. Odaberi m n. J. m. i upiši 216,38.",
		"Centimetri se upisuju bez decimala.", "Kota je od 50 do 400 m.", "Kotu upiši s decimalama, npr. 230,00.",
	}
	arg := []string{"-e", kod}
	for _, u := range ulazi {
		b, err := json.Marshal(u)
		if err != nil {
			t.Fatal(err)
		}
		arg = append(arg, strings.Replace(string(b), "null", `"nema"`, 1))
	}
	izlaz, err := exec.Command(node, arg...).Output()
	if err != nil {
		t.Fatalf("node: %v", err)
	}
	var dobio []string
	if err := json.Unmarshal(izlaz, &dobio); err != nil {
		t.Fatal(err)
	}
	for i := range zeli {
		if dobio[i] != zeli[i] {
			t.Errorf("%v: %q, a treba %q", ulazi[i], dobio[i], zeli[i])
		}
	}
}

// Natpis uz polje kaže koja je to letva objekta, a greška uz drugi vodostaj
// na koji se vodostaj odnosi.
func TestNatpisIPorukaPoStrani(t *testing.T) {
	for _, c := range []struct {
		opis        string
		data        ReadingFormData
		prvi, drugi string
	}{
		{"letva", ReadingFormData{}, "Vodostaj", "Vanjska strana"},
		{"ustava", ReadingFormData{IsSluice: true, DrugaLetva: true}, "Uzvodni vodostaj", "Nizvodni vodostaj"},
		{"crpna stanica s dvije letve", ReadingFormData{DrugaLetva: true}, "Unutarnja strana, kanal", "Vanjska strana"},
	} {
		if p, d := natpisStrane(&c.data, false), natpisStrane(&c.data, true); p != c.prvi || d != c.drugi {
			t.Errorf("%s: %q i %q, a treba %q i %q", c.opis, p, d, c.prvi, c.drugi)
		}
	}
	nijeBroj := errors.New("vodostaj: „2l6“ nije broj")
	if err := porukaVodostaja(poljaVodostaja[0].sto, nijeBroj); err.Error() != "vodostaj: „2l6“ nije broj" {
		t.Errorf("prvi vodostaj: %v", err)
	}
	if err := porukaVodostaja(poljaVodostaja[1].sto, nijeBroj); err.Error() != "nizvodni vodostaj: vodostaj: „2l6“ nije broj" || !errors.Is(err, nijeBroj) {
		t.Errorf("drugi vodostaj: %v", err)
	}
}

// Iz potvrđenog pregleda upisuje se samo redak kojem se vrijeme i vodostaj
// daju pročitati. Jedinica se bilježi samo na letvi koja prima kotu.
func TestPotvrdjenaOcitanja(t *testing.T) {
	jezerce := &models.Station{ID: uuid.New(), Name: "Jezerce", AkumulacijaRetencija: true}
	forma := url.Values{"jedinica": {"m"}, "kad": {"jučer", "2026-06-01T05:00:00Z", "2026-06-01T06:00:00Z", "2026-06-01T07:00:00Z"},
		"vrijednost": {"21636", "oko 3", "21638"}}
	user := &models.User{ID: uuid.New()}
	rds := potvrdjenaOcitanja(forma, jezerce, "ispis", user)
	if len(rds) != 1 {
		t.Fatalf("očitanja: %+v", rds)
	}
	if rd := rds[0]; *rd.LevelCm != 21638 || rd.Jedinica != models.JedinicaM || rd.SourceRef != "ispis:2026-06-01T06:00:00Z" ||
		rd.Source != models.ReadingSourceImport || rd.StationID != jezerce.ID.String() || rd.UserID != user.ID.String() {
		t.Errorf("očitanje: %+v", rd)
	}
	if rds := potvrdjenaOcitanja(forma, &models.Station{ID: uuid.New(), Name: "Brestik"}, "ispis", user); len(rds) != 1 || rds[0].Jedinica != "" {
		t.Errorf("obična letva: %+v", rds)
	}
}
