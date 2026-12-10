package models

import "testing"

// Svaki ključ iz predložaka vraća svoj naziv i nijedan tuđi; ključ koji ne
// postoji vraća se kakav je upisan, da se greška u predlošku vidi na stranici.
// Nazivi su izmišljeni.
func TestNaziviPoKljucu(t *testing.T) {
	n := OrgTerms{
		OrgName: "Primjer vode", Level1Unit: "Uprava", Level1Center: "Glavni centar Primjerovo", Level1CenterShort: "GCP",
		Sector: "Okrug", Sectors: "Okruzi", SectorOffice: "Okružni odjel", SectorOfficeShort: "OO",
		Center: "Centar obrane Primjerovo", CenterShort: "COPR",
		Area: "Sliv", Areas: "Slivovi", AreaShort: "SL", AreaOffice: "Ispostava sliva", AreaOfficeShort: "IS",
		Subcenter: "Podcentar Primjerica", LoginInfo: "Lozinku daje dežurni.",
		// polja bez ključa ne smiju se pojaviti ni pod jednim
		OrgLegalForm: "pravni oblik", OrgRegistryNo: "matični", OrgTaxID: "porezni", LogoMime: "image/png",
	}
	zeli := map[string]string{
		"org": n.OrgName, "direkcija": n.Level1Unit, "gcop": n.Level1Center, "gcop_k": n.Level1CenterShort,
		"sektor": n.Sector, "sektori": n.Sectors, "vgo": n.SectorOffice, "vgo_k": n.SectorOfficeShort,
		"cop": n.Center, "cop_k": n.CenterShort,
		"podrucje": n.Area, "podrucja": n.Areas, "bp": n.AreaShort, "vgi": n.AreaOffice, "vgi_k": n.AreaOfficeShort,
		"podcentar": n.Subcenter, "prijava": n.LoginInfo,
	}
	vidjeno := map[string]string{}
	for kljuc, naziv := range zeli {
		dobio := n.Get(kljuc)
		if dobio != naziv {
			t.Errorf("%s: %q, želi %q", kljuc, dobio, naziv)
		}
		if drugi, ima := vidjeno[dobio]; ima {
			t.Errorf("%s i %s vraćaju isti naziv %q", kljuc, drugi, dobio)
		}
		vidjeno[dobio] = kljuc
	}
	for _, kljuc := range []string{"", "nepoznato", "Sektor", "org_name", "id", "oib"} {
		if dobio := n.Get(kljuc); dobio != kljuc {
			t.Errorf("nepoznati ključ %q: %q, želi isti ključ natrag", kljuc, dobio)
		}
	}
	// prazan naziv ostaje prazan: popunjava ga Filled, ne Get
	if dobio := (OrgTerms{}).Get("sektor"); dobio != "" {
		t.Errorf("prazni nazivi: sektor %q, želi prazno", dobio)
	}
	if dobio := (OrgTerms{}).Filled().Get("bp"); dobio != "BP" {
		t.Errorf("popunjeni zadani nazivi: bp %q, želi BP", dobio)
	}
}
