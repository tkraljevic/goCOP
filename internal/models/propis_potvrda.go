package models

import "time"

// Odluke (25. 11. 2026.) i izvedba stanja (30. 11. 2026.): pročišćeni tekst
// slaže se iz izvornog teksta i potvrda članaka. Administrator za svaki dio
// koji izmjena dira potvrdi prijedlog programa ili ga ispravi; sprema se
// samo potvrda, a stanje propisa nakon izmjene slaže se iz potvrda
// (propisi.SloziStanje). Potvrda putuje razmjenom kao cijeli zapis
// (entitet propisi_potvrde), u zajedničkom kanalu, kao propis i izmjena.

// PotvrdaClanka je potvrđen tekst jednog dijela propisa nakon jedne izmjene.
// Identitet je izveden iz izmjene i oznake dijela (IDPotvrde), pa je ponovna
// potvrda istog dijela nova verzija istog zapisa, a dva administratora koji
// na dva računala potvrde različite dijelove ne pregaze jedan drugoga.
type PotvrdaClanka struct {
	ID          string     `json:"id"`         // = IDPotvrde(IzmjenaID, Oznaka)
	PropisID    string     `json:"propis_id"`  // ime kao stupac roditelja
	IzmjenaID   string     `json:"izmjena_id"` // ime kao stupac roditelja
	Oznaka      string     `json:"oznaka"`     // ista oznaka kao u kazalu dijelova: "clanak-2"
	Dio         DioPropisa `json:"dio"`        // potvrđen tekst dijela; kod brisanog samo oznaka, vrsta i broj
	Brisan      bool       `json:"brisan,omitempty"`
	Ispravljeno bool       `json:"ispravljeno,omitempty"` // administrator je ispravio prijedlog programa
	Razlog      string     `json:"razlog,omitempty"`      // zašto je ispravljen; obavezan uz ispravak
	// Otisci onoga na što se potvrda odnosi (propisi.OtisciPotvrde): uputa
	// izmjene i teksta dijela u stanju prije izmjene. Kad se jedno od toga
	// promijeni, potvrda je zastarjela i dio opet čeka potvrdu.
	OtisakIzmjene string      `json:"otisak_izmjene,omitempty"`
	OtisakPrije   string      `json:"otisak_prije,omitempty"`
	Potvrdio      string      `json:"potvrdio"` // puno ime
	PotvrdioID    string      `json:"potvrdio_id"`
	Potvrdjeno    time.Time   `json:"potvrdjeno"`          // zadnja potvrda
	Uklonjeno     *Uklanjanje `json:"uklonjeno,omitempty"` // samo u spomeniku
	CreatedAt     time.Time   `json:"created_at"`          // prva potvrda
}

// IDPotvrde je stalni identitet potvrde dijela oznaka nakon izmjene
// izmjenaID: "nn-2019-66-1285-izmjena-nn-2023-47-808-potvrda-clanak-2".
func IDPotvrde(izmjenaID, oznaka string) string {
	return izmjenaID + "-potvrda-" + oznaka
}
