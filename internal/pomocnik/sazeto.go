package pomocnik

// Sažeti oblik rezultata (7. 12. 2026.): get_forecasts_summary i get_rain
// bili su dulji od 12.000 znakova, koliko razgovor daje jednom rezultatu,
// pa je model dobivao odrezan JSON (kisa-01, kisa-03, prognoza-09). Ono
// što je isto za sve letve ili slivove stoji jednom na vrhu, a vrijednosti
// su kratki zapisi s imenima termina i dana kao ključevima.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"gocop/internal/models"
)

// NajviseZnakovaSazetog je granica do koje sažeti rezultat mora stati,
// ispod 12.000 znakova razgovora, uz mjesta za current_time i dane koje
// rezultat dobiva na vrhu i uz vremena.
const NajviseZnakovaSazetog = 11000

// redom je JSON objekt s ključevima redom kojim su dodani. Mapa ih slaže
// abecedno, pa bi „10. 12.” stajao prije „2. 12.”, a „+120 h” prije „+24 h”.
type redom []parRedom

type parRedom struct {
	kljuc string
	v     any
}

func (r redom) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, p := range r {
		if i > 0 {
			b.WriteByte(',')
		}
		k, err := json.Marshal(p.kljuc)
		if err != nil {
			return nil, err
		}
		v, err := json.Marshal(p.v)
		if err != nil {
			return nil, err
		}
		b.Write(k)
		b.WriteByte(':')
		b.Write(v)
	}
	b.WriteByte('}')
	return b.Bytes(), nil
}

// brojCm je cijeli broj kakav stoji na zaslonu, bez decimala
func brojCm(v float64) string { return fmt.Sprintf("%.0f", v) }

// vrijednostSRasponom je „221 (211–234)”; bez raspona samo broj
func vrijednostSRasponom(v float64, dolje, gore *float64) string {
	if dolje == nil || gore == nil || *dolje == *gore {
		return brojCm(v)
	}
	return fmt.Sprintf("%s (%s–%s)", brojCm(v), brojCm(*dolje), brojCm(*gore))
}

// kadRijecima je „sutra 8. 12. u 02:00” ili „četvrtak 10. 12. u 14:00”:
// dan riječima, pa datum i sat u našem vremenu
func kadRijecima(t, sad time.Time) string {
	z := t.In(models.Zagreb)
	d := oznakaDana(t, sad)
	if d == "" {
		d = daniTjedna[z.Weekday()]
	}
	return fmt.Sprintf("%s %d. %d. u %s", d, z.Day(), int(z.Month()), z.Format("15:04"))
}

// danKljucem je ključ dana u kiši po danima: „8. 12.”, uz riječ kad je
// dan blizu („sutra 8. 12.”)
func danKljucem(t, sad time.Time) string {
	z := t.In(models.Zagreb)
	s := fmt.Sprintf("%d. %d.", z.Day(), int(z.Month()))
	if d := oznakaDana(t, sad); d != "" {
		s = d + " " + s
	}
	return s
}

// znakova je duljina JSON-a u znakovima, kako je broji razgovor
func znakova(v any) int {
	b, err := json.Marshal(v)
	if err != nil {
		return 0
	}
	return len([]rune(string(b)))
}

// spojiOznake je „+48 h, +72 h: prag redovne obrane; +96 h: …”: oznake s
// istim tekstom zajedno, redom prve pojave
func spojiOznake(oznake, tekstovi []string) string {
	var redoslijed []string
	po := map[string][]string{}
	for i, t := range tekstovi {
		if t == "" {
			continue
		}
		if _, ima := po[t]; !ima {
			redoslijed = append(redoslijed, t)
		}
		po[t] = append(po[t], oznake[i])
	}
	dijelovi := make([]string, 0, len(redoslijed))
	for _, t := range redoslijed {
		dijelovi = append(dijelovi, strings.Join(po[t], ", ")+": "+t)
	}
	return strings.Join(dijelovi, "; ")
}
