package web

import (
	"fmt"
	"strings"

	"gocop/internal/models"
	"gocop/internal/service"
)

// UstrojAkta su sektor i branjeno područje akta te onaj tko ga je ovjerio,
// za zaglavlje i tekst PDF-a; Ovjeritelj treba samo za akt područja
// ovjeren u zamjeni
type UstrojAkta struct {
	Sektor     *models.Sector
	Podrucje   *models.Area
	Ovjeritelj *models.User
}

// memorandumAkta bira zaglavlje akta po potpisniku (Odluke (30. 11. 2026.)):
// akt koji potpisuje rukovoditelj branjenog područja ili njegov zamjenik, a
// područje ima vlastitu ispostavu, nosi ispostavu i podcentar tog područja.
// Akt koji potpisuje rukovoditelj sektora, i kad ovjerava u zamjeni za
// rukovoditelja područja, akt područja izravno sektoru i akt područja bez
// upisane ispostave nose odjel i centar sektora, kao prije. Nacrt se ravna
// po predviđenom potpisniku, ovjeren akt po onome tko ga je ovjerio.
func memorandumAkta(a *models.Akt, t models.OrgTerms, u UstrojAkta) memorandum {
	area := u.Podrucje
	if service.PotpisaoRukovoditeljPodrucja(a, u.Ovjeritelj) && area != nil && area.ID == a.AreaID &&
		!area.DirectToSector && strings.TrimSpace(area.VgiName) != "" {
		return memorandumIspostave(t, area)
	}
	return memorandumSektora(u.Sektor)
}

// ZaglavljeAkta je zaglavlje akta na zaslonu, s istim podacima kao u PDF-u
type ZaglavljeAkta struct {
	Organizacija string
	Jedinica     []string
	Mjesto       string
	Telefon      string
	Centar       string
	Adresa       string
	TelCentra    string
	EpostaCentra string
}

// zaglavljeZaZaslon su podaci zaglavlja PDF-a za papir na zaslonu; nil kad
// nema ni jedinice ni centra
func zaglavljeZaZaslon(t models.OrgTerms, m memorandum) *ZaglavljeAkta {
	if len(m.jedinica) == 0 && m.centar == "" {
		return nil
	}
	return &ZaglavljeAkta{Organizacija: nazivOrganizacije(t), Jedinica: m.jedinica, Mjesto: m.mjesto, Telefon: m.telefon,
		Centar: m.centar, Adresa: m.adresa, TelCentra: m.telCentra, EpostaCentra: m.epostaCentra}
}

// memorandumIspostave je zaglavlje ispostave i podcentra: "VGI Primjer,
// Probnovo" postaje "VODNOGOSPODARSKA ISPOSTAVA" / "ZA MALI SLIV „PRIMJER”",
// a ispod je adresa ispostave ili, dok nije upisana, samo mjesto. Ništa što
// nije upisano ne piše se.
func memorandumIspostave(t models.OrgTerms, area *models.Area) memorandum {
	t = t.Filled()
	sliv, mjesto := slivIMjesto(area.VgiName, t.AreaOfficeShort)
	m := memorandum{jedinica: []string{strings.ToUpper(t.AreaOffice)}, mjesto: mjesto, telefon: area.VgiPhone,
		centar: nazivPodcentra(area), adresa: adresaHR(adresaPodcentra(area)),
		telCentra: area.SubcenterPhone, epostaCentra: area.SubcenterEmail}
	if sliv != "" {
		m.jedinica = append(m.jedinica, "ZA MALI SLIV „"+strings.ToUpper(sliv)+"”")
	}
	if adresa := adresaHR(area.VgiAddress); adresa != "" {
		m.mjesto = adresa
	}
	return m
}

// slivIMjesto dijeli naziv ispostave "VGI Primjer, Probnovo" na sliv
// ("Primjer") i mjesto ("Probnovo"); bez zareza mjesta nema, a sama
// kratica nije naziv sliva
func slivIMjesto(vgi, kratica string) (sliv, mjesto string) {
	vgi = strings.TrimSpace(vgi)
	if i := strings.LastIndex(vgi, ","); i >= 0 {
		vgi, mjesto = strings.TrimSpace(vgi[:i]), strings.TrimSpace(vgi[i+1:])
	}
	for _, k := range []string{kratica, "VGI"} {
		pre := k + " "
		switch {
		case k == "":
			continue
		case strings.EqualFold(vgi, k):
			return "", mjesto
		case len(vgi) > len(pre) && strings.EqualFold(vgi[:len(pre)], pre):
			return strings.TrimSpace(vgi[len(pre):]), mjesto
		}
	}
	return vgi, mjesto
}

// adresaPodcentra je upisana adresa podcentra, a bez nje adresa ispostave:
// podcentar je u pravilu u zgradi ispostave (Odluke (30. 11. 2026.))
func adresaPodcentra(area *models.Area) string {
	if strings.TrimSpace(area.SubcenterAddress) != "" {
		return area.SubcenterAddress
	}
	return area.VgiAddress
}

// nazivPodcentra je naslov bloka ispod zaglavlja ispostave: "Podcentar
// Probnovo" postaje "Podcentar obrane od poplava Probnovo"; bez upisanog
// podcentra stoji podcentar branjenog područja po broju
func nazivPodcentra(area *models.Area) string {
	const naziv = "Podcentar obrane od poplava"
	s := strings.TrimSpace(area.Subcenter)
	if s == "" {
		return fmt.Sprintf("%s branjenog područja %d", naziv, area.ID)
	}
	for _, pre := range []string{naziv, "Podcentar obrane", "Podcentar"} {
		if len(s) >= len(pre) && strings.EqualFold(s[:len(pre)], pre) {
			s = strings.TrimSpace(s[len(pre):])
			break
		}
	}
	if s == "" {
		return naziv
	}
	return naziv + " " + s
}
