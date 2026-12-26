package bp16

import (
	"strings"
	"time"

	"gocop/internal/models"
)

// Vrijednost izvan raspona ručnog upisa ne ulazi u goCOP, a ostatak zapisa
// iz evidencije ulazi: drugi vodostaj ustave, stanje, zapornica, sati
// agregata i napomena. Satno preuzimanje u istom slučaju odbaci cijelo
// očitanje i čeka ispravak izvora; evidencija BP16 se gasi, pa bi se ono
// ispravno iz zapisa izgubilo.

// nemoguce je ono što se iz zapisa ne upisuje jer je izvan raspona: opis za
// ispis i napomenu te zapisi za stranicu letve
type nemoguce struct {
	opis    string
	vrijeme bool // nemoguće je vrijeme, pa zapis nema kamo
	tragovi []models.OdbacenaVrijednost
}

// makniNemoguce makne s očitanja vodostaje izvan raspona i vrati ih.
// Očitanje s nemogućim vremenom ostaje kakvo jest.
func (u *uvozOcitanja) makniNemoguce(rd *models.Reading, udjeli []udio) nemoguce {
	kota := u.kote[rd.StationID]
	izvan := models.IzvanRasponaOcitanja(*rd, kota, time.Now())
	n := nemoguce{tragovi: models.OdbaceneVrijednosti(*rd, izvan)}
	zapis := ", " + tekstTrenutka(rd.MeasuredAt) + ", " + oznakaZapisa(rd.SourceRef) + ": "
	if len(izvan) > 0 && izvan[0].Polje == models.PoljeVrijeme {
		n.opis, n.vrijeme = u.nazivOcitanja(rd)+zapis+"nemoguće vrijeme", true
		return n
	}
	var opisi []string
	for _, d := range udjeli {
		cm := d.vodostaj(rd)
		if *cm != nil && !models.VodostajURasponu(float64(**cm), kota) {
			opisi = append(opisi, d.redak.Naziv+zapis+tekstBroja(*cm)+" cm")
			*cm = nil
		}
	}
	n.opis = strings.Join(opisi, "; ")
	return n
}

// oznakaZapisa je „ustave, zapis 12” iz oznake izvora „directus:ustave:12”
func oznakaZapisa(izvor string) string {
	dijelovi := strings.SplitN(izvor, ":", 3)
	return dijelovi[1] + ", zapis " + dijelovi[2]
}

// uzNapomenu dodaje napomeni očitanja što iz zapisa nije upisano
func (n nemoguce) uzNapomenu(napomena string) string {
	if n.opis == "" {
		return napomena
	}
	return joinNote(napomena, "BP16, nije upisano zbog raspona: "+n.opis)
}

// odbacen broji i nabraja vrijednosti izvan raspona i javlja da se zapis
// zbog njih ne upisuje cijeli: vrijeme mu je nemoguće ili bez tih
// vrijednosti nema ništa za upis
func (u *uvozOcitanja) odbacen(rd *models.Reading, n nemoguce) bool {
	if n.opis == "" {
		return false
	}
	cijeli := n.vrijeme || !nosiPodatke(*rd)
	if cijeli {
		u.rep.Odbaceno++
		n.opis += ". Zapis se ne upisuje"
	}
	u.rep.IzvanRaspona += len(n.tragovi)
	u.rep.IzvanRasponaZapisi = append(u.rep.IzvanRasponaZapisi, n.opis)
	u.tragovi = append(u.tragovi, n.tragovi...)
	return cijeli
}

// upisiSeriju upisuje seriju očitanja i javlja koliko ih je upisano. Zapisi
// o odbačenim vrijednostima idu prvi: kad ne uspiju, očitanja još nema, pa
// ih ponovljeni uvoz ne preskoči.
func (u *uvozOcitanja) upisiSeriju(serija []models.Reading) (int, error) {
	tragovi := u.tragovi
	u.tragovi = nil
	if len(tragovi) > 0 {
		if err := u.deps.Readings.ZabiljeziOdbacene(u.ctx, tragovi); err != nil {
			return 0, err
		}
	}
	return u.deps.Readings.UveziPrekoObjekta(u.ctx, serija)
}
