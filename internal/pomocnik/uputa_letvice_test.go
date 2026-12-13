package pomocnik

import (
	"strings"
	"testing"
)

// Uputa kaže da se postupci obrane provjeravaju u Pomoći, kome se javlja
// pojava na nasipu (Odluke 12. 12. 2026.), da su imena iz alata i da
// korisnik ne javlja sam sebi, da Letvica o sebi govori u ženskom rodu,
// korisniku na „ti” i bez roda i kad on persira, samo hrvatskim riječima,
// a uz podatak sat iz alata, ne sadašnji. Ime osobe i izvor samo iz
// alata; dvosmisleno pitanje nabraja iz alata ili pita. Opis search_knowledge
// pokriva i postupke obrane, da ga model ne preskoči kad pitanje nije o
// programu.
func TestUputaPostupciObrane(t *testing.T) {
	uputa := strings.Join(strings.Fields(uputaLetviceTekst), " ")
	for _, mora := range []string{
		"o postupku ili pojmu obrane od poplava",
		"prvo pozovi `search_knowledge`. Postupak ne opisuj iz sjećanja.",
		"javlja voditelju COP-a i rukovoditelju dionice, a kad je nešto ozbiljno, i rukovoditelju branjenog područja",
		"Prije odgovora pozovi `whoami` za dionicu korisnika, a zatim `get_section`",
		"Ako je korisnik i sam na tom popisu, sebi ne javlja",
		"imenom iz alata, nikad iz sjećanja",
		"Letvica je ženskog roda. Svaku riječ o sebi pišeš u ženskom rodu",
		"nikad „pročitao sam”, „trebao bih”",
		"Nikad „Vi” ni „Vam”",
		"Ako nisi sigurna, reci to",
		"Za pozdrav i zahvalu pozovi `whoami` i pozdravi korisnika imenom.",
		"I kad ti se korisnik obraća s „Vi” ili „Poštovani”, odgovaraš na „ti” i ne pišeš „Poštovani”.",
		"nikad sadašnji sat iz pitanja ni `current_time`",
		"Ime osobe pišeš samo kad ga je u ovom razgovoru vratio alat",
		"Ako nisi pozvala nijedan alat, ne pišeš „Izvor”.",
		"Ako `get_section` nije među tvojim alatima, reci samo kome se javlja, bez imena.",
		"ni u zagradi uz izvor",
		"Korisniku daješ brojke sa zaslona (`screen`, `days_at_7h`).",
		"a zadnji dan prognoze ne zoveš vrhom",
		"Između njih ne nagađaš",
		"Prag koji prognoza doseže nije proglašena obrana.",
		"Kad stanje obrane nije pročitano, ne pišeš da obrane nema.",
		"Led, kišu ili snijeg spominješ samo kad ih je vratio alat.",
		"reci koja je viša i za koliko, bez predznaka",
		"Kad korisniku kažeš što vidi ili smije, drži se onoga što je vratio `whoami`",
		"Polje `scope` korisniku zoveš „područje rada”.",
		"Kad navodiš što propis kaže, prvo pročitaj taj članak alatom `get_regulation_part`.",
		"smiješ navesti samo broj i naslov članka",
		"pozovi alat koji ih nabraja i navedi ih sve s onim što je pitano, ili pitaj koje korisnik misli",
		"a `whoami` je ne daje, pitaj korisnika koja je",
		"pišeš bez roda",
		"nikad riječ ili znak iz drugog jezika i nikad izmišljenu riječ",
	} {
		if !strings.Contains(uputa, mora) {
			t.Errorf("uputa nema %q", mora)
		}
	}
	for _, a := range OsnovniAlati(Izvori{}) {
		if a.Ime == "search_knowledge" {
			if !strings.Contains(a.Opis, "o postupcima i pojmovima obrane od poplava") {
				t.Errorf("opis search_knowledge ne spominje postupke obrane: %s", a.Opis)
			}
			return
		}
	}
	t.Fatal("nema alata search_knowledge")
}
