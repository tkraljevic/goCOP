package service

import (
	"strings"

	"gocop/internal/models"
	"gocop/internal/propisi"
)

// Prikaz promjena u pročišćenom tekstu (Odluke 25. i 27. 11. 2026., crtež
// 15g, 2b, 6b i 7): izbrisano je prekriženo, a dodano crtkano podcrtano,
// svaka izmjena svojom bojom, i za izbrisano i za dodano. Iza promjene stoji
// oznaka izmjene u istoj boji („NN 47/23”). Prekriženo i podcrtano ostaju,
// pa se brisano i dodano razlikuju i bez boje i na ispisu.

// brojBoja je koliko boja izmjena ima stil; peta izmjena opet dobiva prvu
const brojBoja = 4

// BojaIzmjene je izmjena u legendi boja: „NN 84/21” i broj boje 1…4
type BojaIzmjene struct {
	NN   models.IzdanjeNN
	Boja int
}

// bojeIzmjena daje svakoj izmjeni boju redom stupanja na snagu, pa
// izmjena ima istu boju na svim stranicama propisa
func bojeIzmjena(red []models.IzmjenaPropisa) map[models.IzdanjeNN]int {
	out := make(map[models.IzdanjeNN]int, len(red))
	for i, iz := range red {
		out[iz.NN] = i%brojBoja + 1
	}
	return out
}

// KomadPromjene je komad retka: nepromijenjen, izbrisan ili dodan tekst.
// Oznaka je „NN 47/23” iza zadnjeg komada jedne promjene.
type KomadPromjene struct {
	Vrsta  string // propisi.Odsjecak* (isti, izbrisan, dodan)
	Tekst  string
	Boja   int
	Oznaka string
}

// RedakPromjena je jedan redak teksta s promjenama: stavak, rečenica ili
// točka nabrajanja (Razina 1…3 uvlači točke kao u tekstu propisa)
type RedakPromjena struct {
	Razina int
	Komadi []KomadPromjene
}

// PromjeneDijela su promjene jednog dijela: retci, ili brisan dio
type PromjeneDijela struct {
	Retci  []RedakPromjena
	Naslov *RedakPromjena // naslov iznad članka ili naslov priloga, kad ga dio ima u nekom stanju
	Brisan string         // „brisan NN 47/23” za dio koji je izmjena brisala
	Boja   int            // boja izmjene koja je dio brisala
	Ima    bool           // ima barem jednu promjenu
}

// promjeneDijela uspoređuje stanja dijela i slaže retke za prikaz
func promjeneDijela(stanja []propisi.StanjeDijela, boje map[models.IzdanjeNN]int) PromjeneDijela {
	ods := propisi.UsporediDio(stanja)
	if len(ods) == 1 && ods[0].Vrsta == propisi.OdsjecakBrisan {
		// brisan dio: oznaka „brisan NN …” i prijašnji tekst prekrižen u boji te izmjene
		out := PromjeneDijela{Brisan: ods[0].Tekst, Boja: boje[ods[0].Izmjena], Ima: true}
		for j := len(stanja) - 1; j >= 0; j-- {
			if stanja[j].Dio != nil {
				pd := promjeneDijela([]propisi.StanjeDijela{{Dio: stanja[j].Dio}, {Izmjena: ods[0].Izmjena, Dio: &models.DioPropisa{}}}, boje)
				out.Naslov, out.Retci = pd.Naslov, pd.Retci
				break
			}
		}
		return out
	}
	out := PromjeneDijela{}
	retci := redciPromjena(ods, boje)
	if imaNaslov(stanja) && len(retci) > 0 {
		out.Naslov, retci = &retci[0], retci[1:]
	}
	out.Retci = retci
	for _, o := range ods {
		if o.Vrsta != propisi.OdsjecakIsti {
			out.Ima = true
		}
	}
	return out
}

// imaNaslov: dio ima naslov iznad članka u barem jednom stanju, pa je prvi
// redak usporedbe naslov
func imaNaslov(stanja []propisi.StanjeDijela) bool {
	for _, s := range stanja {
		if s.Dio != nil && strings.TrimSpace(s.Dio.Naslov) != "" {
			return true
		}
	}
	return false
}

// redciPromjena dijeli odsječke usporedbe na retke i iza svake promjene
// stavlja oznaku izmjene
func redciPromjena(ods []propisi.Odsjecak, boje map[models.IzdanjeNN]int) []RedakPromjena {
	var retci []RedakPromjena
	var tekstovi []string
	tekuci := RedakPromjena{}
	zavrsi := func() {
		oznaciPromjene(tekuci.Komadi)
		var tekst strings.Builder
		for _, k := range tekuci.Komadi {
			tekst.WriteString(k.Tekst)
		}
		if strings.TrimSpace(tekst.String()) != "" {
			retci = append(retci, tekuci)
			tekstovi = append(tekstovi, tekst.String())
		}
		tekuci = RedakPromjena{}
	}
	for _, o := range ods {
		boja := 0
		if o.Vrsta != propisi.OdsjecakIsti {
			boja = boje[o.Izmjena]
		}
		for i, dio := range strings.Split(o.Tekst, "\n") {
			if i > 0 {
				zavrsi()
			}
			if dio != "" {
				tekuci.Komadi = append(tekuci.Komadi, KomadPromjene{Vrsta: o.Vrsta, Tekst: dio, Boja: boja, Oznaka: o.Izmjena.Kratko()})
			}
		}
	}
	zavrsi()
	for i, r := range propisi.RazineRedaka(tekstovi) {
		retci[i].Razina = r
	}
	return retci
}

// oznaciPromjene ostavlja oznaku izmjene samo na zadnjem komadu svake
// promjene: iza njega je nepromijenjen tekst, promjena druge izmjene ili
// kraj retka
func oznaciPromjene(kk []KomadPromjene) {
	for i := range kk {
		if kk[i].Vrsta == propisi.OdsjecakIsti {
			kk[i].Oznaka = ""
			continue
		}
		if i+1 < len(kk) && kk[i+1].Vrsta != propisi.OdsjecakIsti && kk[i+1].Oznaka == kk[i].Oznaka {
			kk[i].Oznaka = ""
		}
	}
}
