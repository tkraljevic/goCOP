package models

import "fmt"

// Ispravak preuzetih očitanja (Odluke (10. 12. 2026.)): globalni
// administrator kroz pomoćnika na /mcp uklanja, zamjenjuje ili briše
// vodostaj ili protok preuzetih očitanja. Stara vrijednost ne nestaje: ide u
// odbačene kao trag s brojem, oznakom potvrde i očitanjem, pa se ispravak
// može vratiti. Računalo sa starijim programom trag broji među odbačenima
// izvan raspona, a opis kaže što je.
//
// Isti trag ostavlja i čovjek koji preuzetom očitanju promijeni vodostaj u
// obrascu ili tablicom CSV (Odluke (23. 12. 2026.)). Dok trag stoji, a
// vodostaj nije vraćen, očitanje je čovjekovo: program ga ne prepisuje i ne
// uzima ga kao vrijednost mjernog uređaja.
const (
	PoljeIspravakVodostaja = "ispravak vodostaja"
	PoljeIspravakProtoka   = "ispravak protoka"
)

// RucnaIzmjena je oznaka potvrde u tragu koji ostavlja izmjena vodostaja u
// obrascu ili tablicom CSV.
const RucnaIzmjena = "izmjena očitanja"

// TragIspravka je zapis o staroj vrijednosti preuzetog očitanja koju je
// ispravak zamijenio ili uklonio. protok kaže je li vrijednost protok (m³/s)
// ili vodostaj (cm); opis je npr. „ispravak vodostaja, bilo 812 cm”.
func TragIspravka(rd Reading, protok bool, stara float64, oznaka string) OdbacenaVrijednost {
	o := OdbacenaVrijednost{Letva: rd.GaugeKey(), Kad: rd.MeasuredAt, Izvor: rd.Origin, Vrijednost: &stara,
		Ispravak: oznaka, Ocitanje: rd.ID.String()}
	if protok {
		o.Polje, o.Opis = PoljeIspravakProtoka, "ispravak protoka, bilo "+decimalniHR(stara)+" m³/s"
	} else {
		o.Polje, o.Opis = PoljeIspravakVodostaja, "ispravak vodostaja, bilo "+cijeliHR(int(stara))+" cm"
		o.SirovoCm = rd.vrijednostUredjaja()
	}
	return o
}

// TragIzmjene je zapis o vodostaju koji je čovjek promijenio na preuzetom
// očitanju; rd je očitanje prije izmjene, a upisano novi vodostaj. Kad
// vodostaja nije imalo, stare vrijednosti nema, pa se nema što ni vratiti.
func TragIzmjene(rd Reading, upisano *int) OdbacenaVrijednost {
	o := OdbacenaVrijednost{Letva: rd.GaugeKey(), Kad: rd.MeasuredAt, Izvor: rd.Origin, Polje: PoljeIspravakVodostaja,
		Opis: "ispravak vodostaja, prije bez vodostaja", Ispravak: RucnaIzmjena, Ocitanje: rd.ID.String()}
	if rd.LevelCm != nil {
		o = TragIspravka(rd, false, float64(*rd.LevelCm), RucnaIzmjena)
	}
	o.Upisano = &UpisaniVodostaj{Cm: upisano}
	return o
}

// VracaVodostaj javlja da izmjena novo upisuje vodostaj koji je na očitanju
// bio prije prve izmjene, a trag zna i vrijednost mjernog uređaja: tada je sve
// kako je bilo i očitanje opet vrijedi kao preuzeto.
func (o OdbacenaVrijednost) VracaVodostaj(novo Reading) bool {
	return o.SirovoCm != nil && o.Vrijednost != nil && novo.LevelCm != nil && float64(*novo.LevelCm) == *o.Vrijednost
}

// PoljaOdbacenogVodostaja su razlozi zbog kojih je letvi za neki trenutak
// odbačen vodostaj: izvan raspona, lažni skok, iznad gornje granice letve,
// uklonjen kao kvar ili zamijenjen ispravnim.
var PoljaOdbacenogVodostaja = []string{PoljeVodostaj, PoljeKota, PoljeSkok, PoljeIznadNajviseg, PoljeKvar, PoljeIspravakVodostaja}

// UvjetZamijenjenog je uvjet SQL-a nad tablicom readings s oznakom t: vodostaj
// preuzetog očitanja letve upisao je čovjek. Uz takvo očitanje stoji trag
// ispravka vodostaja koji nije vraćen; trag se prepoznaje po očitanju, i kad
// mu je vrijeme poslije promijenjeno, a stariji trag, bez očitanja, po letvi i
// trenutku. Isto vrijedi za očitanje bez vrijednosti uređaja u trenutku za
// koji je letvi vodostaj odbačen iz drugog razloga. To je jedino mjesto na
// kojem piše što program ne smije prepisati ni uzeti kao vrijednost mjernog
// uređaja (Odluke (23. 12. 2026.)).
func UvjetZamijenjenog(t string) string {
	const ispravak = "'" + PoljeIspravakVodostaja + "'"
	return fmt.Sprintf("(%[1]s.source = '%[2]s' AND (EXISTS (SELECT 1 FROM odbacena_ocitanja trag WHERE trag.ocitanje = %[1]s.id AND trag.polje = %[3]s AND trag.vraceno = 0) "+
		"OR EXISTS (SELECT 1 FROM odbacena_ocitanja trag WHERE trag.letva = 'station:' || %[1]s.station_id AND trag.kad = %[1]s.measured_at AND trag.vraceno = 0 "+
		"AND (trag.polje = %[3]s OR (%[1]s.sirovo_cm IS NULL AND trag.polje IN (%[4]s))))))",
		t, ReadingSourceImport, ispravak, popisSQL(PoljaOdbacenogVodostaja))
}

// JePreuzeto javlja da je očitanje vrijednost s javnog izvora ili telemetrije,
// koju je program sam preuzeo ili ju je netko zalijepio s izvora, a ne upis u
// goCOP-u ni uvoz iz stare evidencije.
func (r Reading) JePreuzeto() bool {
	switch r.Origin {
	case "", ReadingOriginGoCOP, ReadingOriginBP16, ReadingOriginArchive, ReadingOriginPomocnik:
		return false
	}
	return r.Source == ReadingSourceImport
}

// BezRacunatogProtoka je očitanje bez protoka koji je program izračunao
// krivuljom iz vodostaja: kad se vodostaj promijeni, taj protok više ne
// vrijedi.
func (r Reading) BezRacunatogProtoka() Reading {
	if r.FlowMethod == FlowMethodKrivulja {
		r.FlowM3s, r.FlowMethod, r.FlowNote = nil, "", ""
	}
	return r
}

// SVrijednoscuUredjaja je očitanje s vrijednošću mjernog uređaja uz vodostaj;
// uz jednak vodostaj ona se ne piše.
func (r Reading) SVrijednoscuUredjaja(sirovo int) Reading {
	r.SirovoCm = nil
	if r.LevelCm != nil && *r.LevelCm != sirovo {
		r.SirovoCm = &sirovo
	}
	return r
}

// vrijednostUredjaja je vodostaj kako ga je poslao mjerni uređaj: prije
// umjerenja i ispravka, ako ih je bilo; nil kad vodostaja nema.
func (r Reading) vrijednostUredjaja() *int {
	if r.SirovoCm != nil {
		return r.SirovoCm
	}
	return r.LevelCm
}
