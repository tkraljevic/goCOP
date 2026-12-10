package models

// Ispravak preuzetih očitanja (Odluke (10. 12. 2026.)): globalni
// administrator kroz pomoćnika na /mcp uklanja, zamjenjuje ili briše
// vodostaj ili protok preuzetih očitanja. Stara vrijednost ne nestaje: ide u
// odbačene kao trag s brojem, oznakom potvrde i očitanjem, pa se ispravak
// može vratiti. Računalo sa starijim programom trag broji među odbačenima
// izvan raspona, a opis kaže što je.
const (
	PoljeIspravakVodostaja = "ispravak vodostaja"
	PoljeIspravakProtoka   = "ispravak protoka"
)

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
	}
	return o
}
