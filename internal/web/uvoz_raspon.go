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
// primiti kotu: svi su u jedinici odabranoj uz ispis, a pregled pokazuje
// vodostaj na letvi. Excel kotu 216,00 zna zapisati kao 216, pa je cijeli broj kota
// kad drugi redci imaju decimale.
func procitajJedinicuUnosa(redci []ZalijepljenoOcitanje, st models.Station, jedinica string, sada time.Time) {
	koteSDecimalama := jedinica == models.JedinicaM && slices.ContainsFunc(redci, func(r ZalijepljenoOcitanje) bool { return decimalaU(r.Upisano) > 0 })
	for i := range redci {
		red := &redci[i]
		if red.Greska != "" {
			continue
		}
		if err := red.uJedinici(st, jedinica, koteSDecimalama, sada); err != nil {
			red.Greska, red.IzvanRaspona = err.Error(), true
		}
	}
}

// uJedinici čita vodostaj retka upisan u zadanoj jedinici na letvi st: kotu
// zapamti za upis, a uz nju izračuna vodostaj na letvi. koteSDecimalama znači
// da ispis kote piše s decimalama.
func (red *ZalijepljenoOcitanje) uJedinici(st models.Station, jedinica string, koteSDecimalama bool, sada time.Time) error {
	if o := models.VrijemeIzvanRaspona(red.Kad, sada); o != nil {
		return o
	}
	decimala := decimalaU(red.Upisano)
	if decimala == 0 && koteSDecimalama && models.JeKota(int(red.Vrijedi)*100) {
		decimala = 2
	}
	cm, err := st.RazinaIzUnosa(red.Vrijedi, decimala, jedinica)
	if err != nil {
		return err
	}
	rd := models.Reading{LevelCm: &cm, Jedinica: jedinica}
	rd.NaPovrsinu(st)
	red.Vrijedi, red.Kota = float64(*rd.LevelCm), rd.KotaCm
	if izvan := st.VrijednostiIzvanRaspona(rd); len(izvan) > 0 {
		return izvan[0]
	}
	return nil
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
		if izvan := letve.IzvanRaspona(red.Novo, &red.Staro); len(izvan) > 0 {
			red.Greska = izvan[0].Error()
			continue
		}
		red.Izmjene = razlike(red.Staro, red.Novo)
	}
}

// jedinicaIspravka uz vodostaj promijenjen u datoteci zabilježi je li kota. U
// datoteci su svi vodostaji u cm: na letvi bez kote nule to su cm kote (21638
// za 216,38 m n. J. m.), a na ostalima cm na letvi, pa takav broj zamijeni
// upisanu kotu.
func jedinicaIspravka(letve service.LetveOcitanja, staro models.Reading, novo *models.Reading) error {
	jedinica, err := jedinicaIzDatoteke(letve[0], staro.LevelCm, novo.LevelCm)
	if err != nil {
		return err
	}
	if jedinica != "" {
		novo.Jedinica = jedinica
	}
	if jedinica, err = jedinicaIzDatoteke(letve[1], staro.Level2Cm, novo.Level2Cm); jedinica != "" {
		novo.Jedinica2 = jedinica
	}
	letve.NaPovrsinu(novo) // da pregled kotu piše u metrima
	return err
}

// jedinicaIzDatoteke je jedinica vodostaja promijenjenog u datoteci na letvi
// st: m kad je to kota, a prazno kad jedinica ostaje kakva jest. Greška je za
// broj koji letva ne prima.
func jedinicaIzDatoteke(st *models.Station, staro, novo *int) (string, error) {
	if !promijenjenUzKotu(st, staro, novo) {
		return "", nil
	}
	kota, samoKota := models.JeKota(*novo), !slices.Contains(st.JediniceUpisa(), models.JedinicaCm)
	switch {
	case kota && samoKota:
		return models.JedinicaM, nil
	case kota:
		return "", fmt.Errorf("%d cm izgleda kao kota vode, a u datoteci su centimetri na letvi", *novo)
	case samoKota && !upisanUCm(staro):
		return "", fmt.Errorf("letva nema kotu nule, pa je u datoteci kota vode u cm: za %s upiši 11250", models.KotaTekst(11250))
	}
	return "", nil
}

// upisanUCm javlja da je ispravljeni vodostaj već u cm na letvi, upisan prije
// nego što je letva počela voditi kotu
func upisanUCm(cm *int) bool { return cm != nil && !models.JeKota(*cm) }

// promijenjenUzKotu javlja da je vodostaj promijenjen na letvi koja prima kotu
func promijenjenUzKotu(st *models.Station, staro, novo *int) bool {
	return st != nil && st.UpisujeKotu() && novo != nil && !istiCm(staro, novo)
}
