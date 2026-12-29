package web

import (
	"fmt"
	"slices"
	"time"

	"gocop/internal/models"
	"gocop/internal/service"
)

// Pregledi skupnog unosa i ispravaka iz datoteke provjeravaju raspon i
// vrijeme isto kao ručni upis. Loš redak se vidi u pregledu s razlogom i ne
// upisuje se, a ostali se upisuju (Odluke (15. 11. 2026.), 4). Prije je jedna
// loša vrijednost nakon potvrde odbila cijeli skupni unos.

// oznaciIzvanRasponaUnosa označava retke skupnog unosa s vremenom u
// budućnosti ili vodostajem izvan raspona letve; kota kaže da letva vodi
// kotu u cm n. m.
func oznaciIzvanRasponaUnosa(redci []ZalijepljenoOcitanje, kota bool, sada time.Time) {
	for i := range redci {
		red := &redci[i]
		if red.Greska != "" {
			continue
		}
		if o := models.VrijemeIzvanRaspona(red.Kad, sada); o != nil {
			red.Greska, red.IzvanRaspona = o.Error(), true
			continue
		}
		if !models.VodostajURasponu(red.Vrijedi, kota) {
			od, do := models.RasponVodostaja(kota)
			red.Greska = fmt.Sprintf("%s je izvan razumnog raspona, od %d do %d cm", vrstaRazine(kota), od, do)
			red.IzvanRaspona = true
		}
	}
}

// procitajJedinicuUnosa čita vodostaje skupnog unosa na letvi koja smije
// primiti kotu: svi su u jedinici odabranoj uz ispis, a pregled pokazuje što
// se sprema. Excel kotu 216,00 zna zapisati kao 216, pa je cijeli broj kota
// kad drugi redci imaju decimale.
func procitajJedinicuUnosa(redci []ZalijepljenoOcitanje, st models.Station, jedinica string, sada time.Time) {
	koteSDecimalama := jedinica == models.JedinicaM && slices.ContainsFunc(redci, func(r ZalijepljenoOcitanje) bool { return decimalaU(r.Upisano) > 0 })
	for i := range redci {
		red := &redci[i]
		if red.Greska != "" {
			continue
		}
		if o := models.VrijemeIzvanRaspona(red.Kad, sada); o != nil {
			red.Greska, red.IzvanRaspona = o.Error(), true
			continue
		}
		decimala := decimalaU(red.Upisano)
		if decimala == 0 && koteSDecimalama && models.JeKota(int(red.Vrijedi)*100) {
			decimala = 2
		}
		cm, err := st.RazinaIzUnosa(red.Vrijedi, decimala, jedinica)
		if err == nil {
			red.Vrijedi = float64(cm)
			if izvan := st.VrijednostiIzvanRaspona(models.Reading{LevelCm: &cm}); len(izvan) > 0 {
				err = izvan[0]
			}
		}
		if err != nil {
			red.Greska, red.IzvanRaspona = err.Error(), true
		}
	}
}

// vrstaRazine je ime vrijednosti letve u poruci
func vrstaRazine(kota bool) string {
	if kota {
		return "kota"
	}
	return "vodostaj"
}

// oznaciIzvanRasponaIspravaka označava ispravke čije su nove vrijednosti ili
// vrijeme izvan raspona. Redak koji se ne mijenja ili se briše ne gleda se.
func oznaciIzvanRasponaIspravaka(redci []RedakOcitanja, letve service.LetveOcitanja, sada time.Time) {
	for i := range redci {
		red := &redci[i]
		if !red.Mijenja() || red.Brisati {
			continue
		}
		if o := models.VrijemeIzvanRaspona(red.Novo.MeasuredAt, sada); o != nil {
			red.Greska = o.Error()
			continue
		}
		if err := jedinicaIspravka(letve, red.Staro, &red.Novo); err != nil {
			red.Greska = err.Error()
			continue
		}
		if izvan := letve.IzvanRaspona(red.Novo); len(izvan) > 0 {
			red.Greska = izvan[0].Error()
			continue
		}
		red.Izmjene = razlike(red.Staro, red.Novo)
	}
}

// jedinicaIspravka uz vodostaj promijenjen u datoteci zabilježi je li kota. U
// datoteci su svi vodostaji u cm: na letvi bez kote nule to su cm kote (21638
// za 216,38 m n. J. m.), a na ostalima cm na letvi.
func jedinicaIspravka(letve service.LetveOcitanja, staro models.Reading, novo *models.Reading) error {
	for i, v := range [2]struct {
		staro, novo *int
		jedinica    *string
	}{{staro.LevelCm, novo.LevelCm, &novo.Jedinica}, {staro.Level2Cm, novo.Level2Cm, &novo.Jedinica2}} {
		st := letve[i]
		if st == nil || !st.UpisujeKotu() || v.novo == nil || istiCm(v.staro, v.novo) {
			continue
		}
		jedinice := st.JediniceUpisa()
		switch kota := models.JeKota(*v.novo); {
		case kota && len(jedinice) == 1 && jedinice[0] == models.JedinicaM:
			*v.jedinica = models.JedinicaM
			if i == 0 {
				novo.NaPovrsinu(*st) // da pregled kotu piše u metrima
			}
		case kota:
			return fmt.Errorf("%d cm izgleda kao kota vode, a u datoteci su centimetri na letvi", *v.novo)
		case !slices.Contains(jedinice, models.JedinicaCm) && (v.staro == nil || models.JeKota(*v.staro)):
			return fmt.Errorf("letva nema kotu nule, pa je u datoteci kota vode u cm: za %s upiši 11250", models.KotaTekst(11250))
		}
	}
	return nil
}
