package pretplate

// Pravila pretplate bez baze: opis pravila na ekranu, koji kanal pravilo
// pokriva, koju razinu sadržaja i koliko dugo sadržaj ostaje. Upis pravila
// u bazu provjeravaju testovi u peers (pretplate_rubovi_test.go).

import (
	"strings"
	"testing"

	"gocop/internal/ledger"
)

// Pravilo se na ekranu čita kao rečenica: vrsta, gdje, kada, razina i rok
// sadržaja. Područje ima prednost pred sektorom, a arhiva nema godina.
func TestOpisPretplate(t *testing.T) {
	for _, p := range []struct {
		s    Subscription
		opis string
	}{
		{Subscription{}, "sve vrste, sva područja, sve godine"},
		{Subscription{Kind: ledger.ChannelReadings, AreaID: 16, SectorID: "P", YearFrom: 2024, YearTo: 2026},
			"očitanja, BP 16, 2024.–2026."},
		{Subscription{Kind: ledger.ChannelJournals, SectorID: "P", YearFrom: 2026, YearTo: 2026},
			"dnevnici, sektor P, 2026."},
		{Subscription{Kind: ledger.ChannelPrijave, YearFrom: 2025}, "prijave s terena, sva područja, od 2025."},
		{Subscription{Kind: ledger.ChannelVodocuvar, YearTo: 2025, Razina: RazinaKazalo},
			"vodočuvarski dnevnik, sva područja, do 2025., samo kazalo"},
		{Subscription{Kind: ledger.ChannelArhiva, AreaID: 3, YearFrom: 2020, Razina: RazinaPregled, DrziDana: 1},
			"arhiva vodostaja, BP 3, cijela povijest, samo pregledi, sadržaj 1 dan"},
		{Subscription{Razina: RazinaSve, DrziDana: 3}, "sve vrste, sva područja, sve godine, sadržaj 3 dana"},
		{Subscription{DrziDana: 30}, "sve vrste, sva područja, sve godine, sadržaj 30 dana"},
		{Subscription{Kind: "nepoznata"}, "sve vrste, sva područja, sve godine"},
	} {
		if got := p.s.Label(); got != p.opis {
			t.Errorf("%+v: %q, očekivano %q", p.s, got, p.opis)
		}
	}
}

// Pravilo pokriva kanal kad se slažu vrsta, područje (ili sektor područja)
// i godine. Paket arhive nosi cijelu povijest, pa za njega godine ne vrijede
// ni uz jedno pravilo koje ga pokriva: „arhiva”, „sve vrste” za područje ili
// sektor i „sve vrste” za sva područja (Odluke (13. 10. 2026.)).
func TestPraviloPokrivaKanal(t *testing.T) {
	sektor := func(area int) string {
		if area == 16 {
			return "P"
		}
		return "D"
	}
	kanal := "ocitanja/16/2026"
	for _, p := range []struct {
		ime     string
		pravilo Subscription
		kanal   string
		pokriva bool
	}{
		{"druga vrsta", Subscription{Kind: ledger.ChannelJournals}, kanal, false},
		{"ista vrsta", Subscription{Kind: ledger.ChannelReadings}, kanal, true},
		{"drugo područje", Subscription{AreaID: 3}, kanal, false},
		{"drugi sektor", Subscription{SectorID: "D"}, kanal, false},
		{"sektor područja", Subscription{SectorID: "P"}, kanal, true},
		{"područje ispred sektora", Subscription{AreaID: 16, SectorID: "D"}, kanal, true},
		{"prije godine od", Subscription{YearFrom: 2027}, kanal, false},
		{"poslije godine do", Subscription{YearTo: 2025}, kanal, false},
		{"unutar godina", Subscription{YearFrom: 2026, YearTo: 2026}, kanal, true},
		{"arhiva bez godina", Subscription{Kind: ledger.ChannelArhiva, YearFrom: 2030, YearTo: 2031}, "arhiva/16/0", true},
		{"arhiva ne pokriva očitanja", Subscription{Kind: ledger.ChannelArhiva, AreaID: 16}, kanal, false},
		// sve vrste za područje: arhiva tog područja bez obzira na godine
		{"sve vrste s godinama, arhiva područja", Subscription{AreaID: 16, YearFrom: 2025, YearTo: 2026}, "arhiva/16/0", true},
		{"sve vrste od godine, arhiva sektora", Subscription{SectorID: "P", YearFrom: 2025}, "arhiva/16/0", true},
		{"sve vrste do godine, arhiva", Subscription{YearTo: 2020}, "arhiva/16/0", true},
		{"sve vrste, arhiva drugog područja", Subscription{AreaID: 3, YearFrom: 2025}, "arhiva/16/0", false},
		{"sve vrste, arhiva drugog sektora", Subscription{SectorID: "D", YearFrom: 2025}, "arhiva/16/0", false},
		{"druga vrsta, arhiva", Subscription{Kind: ledger.ChannelReadings, AreaID: 16}, "arhiva/16/0", false},
		{"sve vrste s godinama i dalje ograđuju očitanja", Subscription{AreaID: 16, YearFrom: 2025, YearTo: 2025}, kanal, false},
		// sve vrste za sva područja (zadani obrazac, s godinom početka):
		// cijela arhiva, i strane i meteorološke letve (područje 0)
		{"sve vrste za sva područja od godine, arhiva", Subscription{YearFrom: 2026}, "arhiva/16/0", true},
		{"sve vrste za sva područja od godine, strana letva", Subscription{YearFrom: 2026}, "arhiva/0/0", true},
		{"sve vrste za sva područja s godinama, arhiva", Subscription{YearFrom: 2025, YearTo: 2026}, "arhiva/3/0", true},
		{"sve vrste za sva područja bez godina, strana letva", Subscription{}, "arhiva/0/0", true},
		{"sve vrste za sva područja od godine i dalje ograđuju očitanja", Subscription{YearFrom: 2027}, kanal, false},
		{"arhiva za sva područja s godinama", Subscription{Kind: ledger.ChannelArhiva, YearFrom: 2026}, "arhiva/0/0", true},
		{"sve vrste za područje, strana letva", Subscription{AreaID: 16, YearFrom: 2026}, "arhiva/0/0", false},
	} {
		w := Wants{Rules: []Subscription{p.pravilo}}
		if got := w.Match(p.kanal, sektor); got != p.pokriva {
			t.Errorf("%s: pokriva %v, očekivano %v", p.ime, got, p.pokriva)
		}
	}
}

// Paket arhive dohvaća se uz pravilo „sve vrste” za područje kao i uz
// pravilo samo za arhivu, a godine pravila ne ograđuju ga. Razina sadržaja
// za paket ne vrijedi: paket su podaci vodostaja, a ne PDF ili slika uz
// zapis, pa stiže i uz „Samo pregledi” i „Samo kazalo” (Odluke
// (13. 10. 2026.)). Rok držanja vrijedi kao za ostalo. Pravilo drugog
// područja paket ne donosi, a PDF uz zapise i dalje prati razinu.
func TestSveVrstePokrivajuPaketArhive(t *testing.T) {
	sektor := func(int) string { return "P" }
	const paket = "application/vnd.gocop.arhiva"
	w := Wants{Rules: []Subscription{
		{AreaID: 16, YearFrom: 2025, YearTo: 2026, Razina: RazinaSve, DrziDana: 30},
		{AreaID: 3, YearFrom: 2025, Razina: RazinaKazalo},
		{AreaID: 4, YearFrom: 2025, Razina: RazinaPregled},
		{Kind: ledger.ChannelArhiva, AreaID: 7, Razina: RazinaKazalo},
	}}
	if got := w.RazinaZa("arhiva/16/0", sektor); got != RazinaSve {
		t.Errorf("razina arhive BP 16: %q", got)
	}
	if got := w.DrziDanaZa("arhiva/16/0", sektor); got != 30 {
		t.Errorf("rok sadržaja arhive BP 16: %d", got)
	}
	for _, p := range []struct {
		kanal, vrsta string
		zeli         bool
	}{
		{"arhiva/16/0", paket, true},
		{"arhiva/3/0", paket, true}, // samo kazalo
		{"arhiva/4/0", paket, true}, // samo pregledi
		{"arhiva/7/0", paket, true}, // pravilo samo za arhivu, samo kazalo
		{"arhiva/5/0", paket, false},
		{"prijave/3/2026", "application/pdf", false},
		{"prijave/4/2026", "application/pdf", false},
		{"prijave/4/2026", "image/jpeg", true},
	} {
		if got := w.ZeliSadrzaj(p.kanal, p.vrsta, sektor); got != p.zeli {
			t.Errorf("%s, %s: dohvaća se %v, očekivano %v", p.kanal, p.vrsta, got, p.zeli)
		}
	}
}

// Sadržaj kanala ostaje onoliko dana koliko kaže najdulje pravilo koje ga
// pokriva; pravilo bez roka (0) znači trajno i ima prednost. Zajednički
// kanal, uredski čvor i kanal bez pravila nemaju roka.
func TestRokDrzanjaSadrzaja(t *testing.T) {
	bezSektora := func(int) string { return "" }
	kanal := "prijave/16/2026"
	if got := (Wants{All: true, Rules: []Subscription{{DrziDana: 5}}}).DrziDanaZa(kanal, bezSektora); got != 0 {
		t.Errorf("uredski čvor: %d", got)
	}
	if got := (Wants{Rules: []Subscription{{DrziDana: 5}}}).DrziDanaZa("", bezSektora); got != 0 {
		t.Errorf("zajednički kanal: %d", got)
	}
	for _, p := range []struct {
		ime   string
		rules []Subscription
		dana  int
	}{
		{"bez pravila", nil, 0},
		{"pravilo drugog područja", []Subscription{{AreaID: 3, DrziDana: 365}}, 0},
		{"najdulje od dva", []Subscription{{AreaID: 16, DrziDana: 30}, {Kind: "prijave", DrziDana: 90}, {AreaID: 3, DrziDana: 365}}, 90},
		{"kraći poslije duljeg", []Subscription{{DrziDana: 90}, {AreaID: 16, DrziDana: 30}}, 90},
		{"trajno ima prednost", []Subscription{{AreaID: 16, DrziDana: 30}, {Kind: "prijave"}}, 0},
	} {
		if got := (Wants{Rules: p.rules}).DrziDanaZa(kanal, bezSektora); got != p.dana {
			t.Errorf("%s: %d dana, očekivano %d", p.ime, got, p.dana)
		}
	}
}

// Zajednički kanal i čvor koji prati sve dobivaju sve: svaki kanal, puni
// sadržaj i bez roka. Kanal koji pokriva samo pravilo kazala ne donosi ni
// sliku ni PDF.
func TestSveIZajednickiKanal(t *testing.T) {
	bezSektora := func(int) string { return "" }
	sve := Wants{All: true}
	kazalo := Wants{Rules: []Subscription{{Kind: ledger.ChannelPrijave, AreaID: 16, Razina: RazinaKazalo}}}
	for _, w := range []Wants{sve, kazalo} {
		if !w.Match("", bezSektora) || w.RazinaZa("", bezSektora) != RazinaSve || !w.ZeliSadrzaj("", "application/pdf", bezSektora) {
			t.Errorf("%+v: zajednički kanal nije cijeli", w)
		}
	}
	if !sve.Match("ocitanja/3/2026", bezSektora) || sve.RazinaZa("ocitanja/3/2026", bezSektora) != RazinaSve {
		t.Error("čvor koji prati sve ne dobiva kanal drugog područja")
	}
	if kazalo.RazinaZa("prijave/16/2026", bezSektora) != RazinaKazalo || kazalo.ZeliSadrzaj("prijave/16/2026", "image/jpeg", bezSektora) {
		t.Error("pravilo kazala donosi sliku")
	}
	if kazalo.RazinaZa("prijave/3/2026", bezSektora) != RazinaKazalo || kazalo.Match("prijave/3/2026", bezSektora) {
		t.Error("kanal bez pravila nije samo kazalo")
	}
}

// Pravilo s nepoznatom vrstom ili razinom, ili s godinama obrnutim redom,
// ne prolazi, a greška je rečenica za stranicu pretplata. Ostalo se svede
// na zapisani oblik: vrsta i sektor bez razmaka, sektor velikim slovima,
// prazna razina je „sve”, negativan rok je trajno, a arhiva nema godina i
// uvijek ima puni sadržaj.
func TestSvediPravilo(t *testing.T) {
	for ime, p := range map[string]struct {
		r      Subscription
		poruka string
	}{
		"vrsta":          {Subscription{Kind: "vodostaji"}, "Pretplata nije dodana: vrsta mora biti"},
		"razina":         {Subscription{Razina: "puno"}, "Pretplata nije dodana: sadržaj uz zapise"},
		"razina arhive":  {Subscription{Kind: ledger.ChannelArhiva, Razina: "puno"}, "Pretplata nije dodana: sadržaj uz zapise"},
		"godine obrnuto": {Subscription{YearFrom: 2026, YearTo: 2024}, "Pretplata nije dodana: godina u polju „Do godine” je prije godine u polju „Od godine”."},
	} {
		if _, err := Svedi(p.r); err == nil || !strings.HasPrefix(err.Error(), p.poruka) {
			t.Errorf("%s: pravilo je prošlo ili poruka nije rečenica: %v", ime, err)
		}
	}
	for _, p := range []struct {
		r, svedeno Subscription
	}{
		{Subscription{Kind: " ocitanja ", SectorID: " p ", DrziDana: -5},
			Subscription{Kind: ledger.ChannelReadings, SectorID: "P", Razina: RazinaSve}},
		{Subscription{Kind: ledger.ChannelVodocuvar, AreaID: 16, YearFrom: 2026, YearTo: 2026, Razina: RazinaKazalo, DrziDana: 14},
			Subscription{Kind: ledger.ChannelVodocuvar, AreaID: 16, YearFrom: 2026, YearTo: 2026, Razina: RazinaKazalo, DrziDana: 14}},
		{Subscription{Kind: ledger.ChannelArhiva, AreaID: 17, YearFrom: 2026, YearTo: 2024, Razina: RazinaPregled, DrziDana: 30},
			Subscription{Kind: ledger.ChannelArhiva, AreaID: 17, Razina: RazinaSve, DrziDana: 30}},
	} {
		if got, err := Svedi(p.r); err != nil || got != p.svedeno {
			t.Errorf("%+v: svedeno %+v (%v), očekivano %+v", p.r, got, err, p.svedeno)
		}
	}
}
