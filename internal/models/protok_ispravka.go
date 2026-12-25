package models

import (
	"strconv"
	"strings"
	"time"
)

// Protok uz vodostaj ispravljen po ručnom očitanju (Odluke (5. 12. 2026.)).
//
// Protok koji izvor računa iz vodostaja vrijedi za vrijednost mjernog
// uređaja. Kad se vodostaj ispravi po ručnom očitanju, taj protok više ne
// pripada vodostaju uz koji stoji, pa ga goCOP tada računa sam, svojom
// krivuljom, iz ispravljenog vodostaja. Protok izvora ostaje zapisan u
// bilješci, da se ne izgubi. Kad krivulje nema ili je vodostaj izvan njezina
// raspona, protok izvora ostaje, a bilješka kaže da je dan uz neispravljenu
// vrijednost uređaja. Isto vrijedi pri preuzimanju (javnivodostaji) i kad se
// ispravak poslije promijeni (repository.IspraviTelemetriju).

const (
	// BiljeskaIspravljenogVodostaja počinje bilješku protoka koji je goCOP
	// izračunao svojom krivuljom iz ispravljenog vodostaja, umjesto protoka
	// izvora. Iza nje stoji protok izvora i krajBiljeskeIspravljenog.
	BiljeskaIspravljenogVodostaja = "izračunat iz ispravljenog vodostaja krivuljom goCOP-a; izvor je dao "
	krajBiljeskeIspravljenog      = " m³/s " + UzNeispravljenuVrijednost

	// BiljeskaNeispravljenogUredjaja stoji na kraju bilješke protoka izvora
	// koji je ostao uz ispravljeni vodostaj, jer ga naša krivulja ne može
	// zamijeniti.
	BiljeskaNeispravljenogUredjaja = "izvor ga je dao " + UzNeispravljenuVrijednost

	// UzNeispravljenuVrijednost je kraj obiju bilješki: protok koji je dao
	// izvor ne pripada vodostaju uz koji stoji.
	UzNeispravljenuVrijednost = "uz neispravljenu vrijednost uređaja"
)

// ProtokOcitanja je protok očitanja s načinom i bilješkom.
type ProtokOcitanja struct {
	M3s      *float64
	Metoda   string
	Biljeska string
}

// ProtokIzNaseKrivulje javlja je li protok očitanja izračunao goCOP svojom
// krivuljom: kad ga izvor nije dao (BiljeskaNaseKrivulje) ili umjesto protoka
// izvora, iz ispravljenog vodostaja (BiljeskaIspravljenogVodostaja). Takav
// protok nije podatak izvora.
func ProtokIzNaseKrivulje(metoda, biljeska string) bool {
	return metoda == FlowMethodKrivulja &&
		(biljeska == BiljeskaNaseKrivulje || strings.HasPrefix(biljeska, BiljeskaIspravljenogVodostaja))
}

// ProtokIzvora je protok kako ga je dao izvor: nil kad ga je izračunao goCOP
// jer ga izvor nije dao, a uz protok iz ispravljenog vodostaja onaj koji je
// izvor dao uz neispravljenu vrijednost uređaja, iz bilješke.
func ProtokIzvora(protok *float64, metoda, biljeska string) *float64 {
	if protok == nil || !ProtokIzNaseKrivulje(metoda, biljeska) {
		return protok
	}
	if q, ok := protokIzBiljeske(biljeska); ok {
		return &q
	}
	return nil
}

// ProtokKrivuljom je protok iz krivulje koja vrijedi u trenutku kad. Netočno
// kad nijedna ne vrijedi ili je vodostaj izvan njezina raspona.
func ProtokKrivuljom(krivulje []HQKrivulja, kad time.Time, vodostajCm int) (float64, bool) {
	k := KrivuljaUTrenutku(krivulje, kad)
	if k == nil {
		return 0, false
	}
	return k.Protok(vodostajCm)
}

// UzVodostaj je protok očitanja kojem je vodostaj promijenio ispravak po
// ručnom očitanju; ispravljeno je netočno kad ispravka više nema, pa vrijedi
// vrijednost uređaja.
//
// Protok iz naše krivulje računa se ponovno iz novog vodostaja; izvan raspona
// krivulje se briše, kao pri preuzimanju. Očitanje bez protoka dobije ga kao
// pri preuzimanju. Protok izvora uz ispravljeni vodostaj zamijeni se našim, a
// kad krivulja to ne može, ostaje uz bilješku. Kad ispravka više nema, vrati
// se protok izvora.
func (p ProtokOcitanja) UzVodostaj(krivulje []HQKrivulja, kad time.Time, vodostajCm int, ispravljeno bool) ProtokOcitanja {
	q, ima := ProtokKrivuljom(krivulje, kad, vodostajCm)
	nas := func(biljeska string) ProtokOcitanja {
		return ProtokOcitanja{M3s: &q, Metoda: FlowMethodKrivulja, Biljeska: biljeska}
	}
	izvora, ok := p.izvora()
	switch {
	case !ok && ima:
		return nas(BiljeskaNaseKrivulje)
	case !ok && p.M3s == nil:
		return p
	case !ok:
		return ProtokOcitanja{}
	case !ispravljeno:
		return izvora
	case ima:
		return nas(BiljeskaIspravljenogVodostaja + zarezHR(*izvora.M3s, 6) + krajBiljeskeIspravljenog)
	}
	izvora.Biljeska = sBiljeskomUredjaja(izvora.Biljeska)
	return izvora
}

// izvora je protok koji je dao izvor, s njegovim načinom i bilješkom, bez
// naše bilješke o neispravljenoj vrijednosti uređaja. Netočno kad ga nema:
// očitanje je bez protoka ili ga je goCOP izračunao jer ga izvor nije dao.
// Protoku iz ispravljenog vodostaja izvorni način i bilješka se ne čuvaju,
// pa ostaje način krivulja bez bilješke.
func (p ProtokOcitanja) izvora() (ProtokOcitanja, bool) {
	switch {
	case p.M3s == nil:
		return p, false
	case !ProtokIzNaseKrivulje(p.Metoda, p.Biljeska):
		p.Biljeska = bezBiljeskeUredjaja(p.Biljeska)
		return p, true
	}
	q, ok := protokIzBiljeske(p.Biljeska)
	return ProtokOcitanja{M3s: &q, Metoda: FlowMethodKrivulja}, ok
}

// protokIzBiljeske čita protok izvora iz bilješke protoka iz ispravljenog
// vodostaja.
func protokIzBiljeske(biljeska string) (float64, bool) {
	broj, pocetak := strings.CutPrefix(biljeska, BiljeskaIspravljenogVodostaja)
	broj, kraj := strings.CutSuffix(broj, krajBiljeskeIspravljenog)
	if !pocetak || !kraj {
		return 0, false
	}
	q, err := strconv.ParseFloat(strings.Replace(broj, ",", ".", 1), 64)
	return q, err == nil
}

// sBiljeskomUredjaja dopiše bilješci protoka izvora da je dan uz
// neispravljenu vrijednost uređaja.
func sBiljeskomUredjaja(biljeska string) string {
	if biljeska == "" {
		return BiljeskaNeispravljenogUredjaja
	}
	return biljeska + "; " + BiljeskaNeispravljenogUredjaja
}

// bezBiljeskeUredjaja vraća bilješku protoka izvora kakvu je izvor dao.
func bezBiljeskeUredjaja(biljeska string) string {
	if b, ima := strings.CutSuffix(biljeska, BiljeskaNeispravljenogUredjaja); ima {
		return strings.TrimSuffix(b, "; ")
	}
	return biljeska
}
