// Protok uz vodostaj letvi s PEGELONLINE-a. Njemačke letve na Dunavu
// (Hofkirchen, Schwabelweis) protok objavljuju na istom servisu, kao zaseban
// niz Q iste postaje (DL-DE->Zero-2.0). Austrijske letve PEGELONLINE vodi samo
// s vodostajem; njihov protok objavljuje eHYD (CC BY 4.0, „Datenquelle:
// ehyd.gv.at”), i to samo zadnju vrijednost. Ona se uzima samo kad je s
// punog sata: ne prosječi se i ne dopunjuje unatrag.
//
// Protok koji ne stigne ne smeta vodostaju: letva se i dalje upisuje, samo
// bez protoka.
package javnivodostaji

import (
	"context"
	"encoding/json"
	"math"
	"strings"
	"time"
)

// AdresaEHYDPostaje je zapis zadnje vrijednosti jedne letve u eHYD-u
const AdresaEHYDPostaje = "https://gis.lfrz.gv.at/api/geodata/i000501/ogc/features/v1/collections/i000501:pegel_aktuell/items/"

// hzbZaPegelOnline veže austrijsku letvu na PEGELONLINE-u (UUID) s brojem
// iste letve u eHYD-u (HZB), za protok koji PEGELONLINE nema
var hzbZaPegelOnline = map[string]string{
	"c389c9e2-a5d8-4104-a4cf-510ade44f143": "207019", // Achleiten
	"56178f74-b3ef-4192-aad5-4f82d4a91a59": "207357", // Kienstock
	"35846b8b-e589-4654-9eb5-a650048f8468": "207373", // Wildungsmauer
}

const (
	biljeskaPegelOnline = "preračunat iz vodostaja krivuljom službe, s " + PodrijetloPegelOnline
	biljeskaEHYD        = "preračunat iz vodostaja krivuljom službe, s " + PodrijetloEHYD + "; neprovjeren podatak"
)

// AdresaEHYD je adresa zadnje vrijednosti letve s brojem hzb
func AdresaEHYD(hzb string) string { return AdresaEHYDPostaje + hzb + "?f=json" }

// AdresaProtokaPegelOnline je niz protoka postaje zadnja dva dana
func AdresaProtokaPegelOnline(uuid string) string {
	return PegelOnlineBase + "/stations/" + strings.TrimSpace(uuid) + "/Q/measurements.json?start=P2D"
}

// protokPegelOnline dohvaća protok postaje i pridružuje ga vodostajima istog
// sata. Greška izvora protoka nije greška letve: vodostaji ostaju kakvi jesu.
func (p PegelOnline) protokPegelOnline(ctx context.Context, c *Client, uuid string, vodostaji []Redak) []Redak {
	if hzb, ok := hzbZaPegelOnline[uuid]; ok {
		adresa := AdresaEHYD(hzb)
		if p.BaseEHYD != "" {
			adresa = p.BaseEHYD
		}
		b, err := c.dohvati(ctx, adresa)
		if err != nil {
			return vodostaji
		}
		return dopuniProtokomIz(vodostaji, protokEHYDNaPunomSatu(b), biljeskaEHYD)
	}
	adresa := AdresaProtokaPegelOnline(uuid)
	if p.BaseProtoka != "" {
		adresa = p.BaseProtoka
	}
	b, err := c.dohvati(ctx, adresa)
	if err != nil {
		// Postaja bez niza Q javlja 404; to nije kvar nego stanje.
		return vodostaji
	}
	return dopuniProtokomIz(vodostaji, CitajProtokPegelOnline(b), biljeskaPegelOnline)
}

// CitajProtokPegelOnline čita niz Q: samo vrijednosti s punog sata, kao i
// vodostaj. Neispravan odgovor daje prazno.
func CitajProtokPegelOnline(b []byte) []Redak {
	var mjerenja []pegelOnlineMjerenje
	if json.Unmarshal(b, &mjerenja) != nil {
		return nil
	}
	var out []Redak
	for _, m := range mjerenja {
		kad, err := time.Parse(time.RFC3339, m.Timestamp)
		if err != nil || !kad.Equal(kad.Truncate(time.Hour)) ||
			math.IsNaN(m.Value) || math.IsInf(m.Value, 0) || m.Value < 0 {
			continue
		}
		out = append(out, Redak{Kad: kad.UTC(), FlowM3s: floatPtr(m.Value)})
	}
	return out
}

// protokEHYDNaPunomSatu vraća zadnji protok iz eHYD-a samo kad je s punog
// sata; vrijednost s četvrti sata se ne uzima
func protokEHYDNaPunomSatu(b []byte) []Redak {
	redci, err := CitajEHYD(b)
	if err != nil || len(redci) != 1 {
		return nil
	}
	r := redci[0]
	if r.FlowM3s == nil || *r.FlowM3s < 0 || !r.Kad.Equal(r.Kad.Truncate(time.Hour)) {
		return nil
	}
	return []Redak{r}
}
