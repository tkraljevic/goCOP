package led

import (
	"database/sql"
	"errors"
	"fmt"
	"log"
	"time"
)

// DanaPrijeSezone je koliko dana prije početka sezone se čitaju
// temperature: zbroj koji je počeo krajem studenoga teče i u prosincu.
const DanaPrijeSezone = 30

// Izvor slaže procjenu leda iz satnih temperatura u bazi oborina.
type Izvor struct {
	Postavke func() Postavke
	// Temperature vraća satne temperature po šifri točke za sate od–do
	// (sat od epohe), npr. drugi rezultat oborine.Uvoznik.SnijegITemperatura.
	Temperature func(od, do int64) (map[string]map[int64]float64, error)
	Lokacija    *time.Location
	Sada        func() time.Time // nil znači time.Now
	// TemperatureVode vraća mjerenja temperature vode po šifri postaje od
	// trenutka od, s rangom izvora (upis, telemetrija, HIS2000, susjed); nil
	// znači da ih nema, pa zbroj računa samo zrak.
	TemperatureVode func(postaje []Postaja, od time.Time) (map[string][]MjerenjeVode, error)
	// Javi bilježi grešku koja procjenu ne zaustavlja; nil znači log.Printf.
	Javi func(format string, v ...any)
}

// Stanja vraća procjenu za postaje; nil kad je procjena isključena ili je
// izvan sezone.
func (iz *Izvor) Stanja() ([]Stanje, error) {
	p := iz.Postavke()
	sada := iz.sada().In(iz.Lokacija)
	if !p.Ukljucen || !p.USezoni(sada) {
		return nil, nil
	}
	od := p.PocetakCitanja(sada)
	do := sada.Add(DanaPrognoze * 24 * time.Hour)
	sati, err := iz.Temperature(od.Unix()/3600, do.Unix()/3600)
	if err != nil {
		return nil, fmt.Errorf("led: temperature: %w", err)
	}
	dani := map[string][]Dan{}
	for _, po := range p.Postaje {
		dani[po.Kod] = DnevneTemperature(sati[KodTocke(po.Kod)], iz.Lokacija, sada.Unix()/3600)
	}
	iz.dodajVodu(p, od, dani)
	return Izracunaj(p, dani, sada), nil
}

// dodajVodu stavlja uz dane jutarnju temperaturu vode. Bez nje zbroj računa
// samo zrak, kao prije, pa greška čitanja vode procjenu ne zaustavlja.
func (iz *Izvor) dodajVodu(p Postavke, od time.Time, dani map[string][]Dan) {
	if iz.TemperatureVode == nil {
		return
	}
	mjerenja, err := iz.TemperatureVode(p.Postaje, od)
	if err != nil {
		javi := iz.Javi
		if javi == nil {
			javi = log.Printf
		}
		javi("led: temperatura vode: %v", err)
		return
	}
	for kod, d := range dani {
		uzVodu(d, DnevnaVoda(mjerenja[kod], iz.Lokacija))
	}
}

func (iz *Izvor) sada() time.Time {
	if iz.Sada == nil {
		return time.Now()
	}
	return iz.Sada()
}

// PocetakCitanja je DanaPrijeSezone prije početka sezone kojoj dan
// pripada: od tada se čitaju temperature i od tada ih izdanje šalje.
func (p Postavke) PocetakCitanja(sada time.Time) time.Time {
	god := sada.Year()
	pocetak := time.Date(god, p.SezonaOd.Mjesec, p.SezonaOd.Dan, 0, 0, 0, 0, sada.Location())
	if pocetak.After(sada) {
		pocetak = pocetak.AddDate(-1, 0, 0)
	}
	return pocetak.AddDate(0, 0, -DanaPrijeSezone)
}

// Tocka je mjesto za koje se preuzima temperatura.
type Tocka struct {
	Code     string
	Lat, Lon float64
}

// TockeIzRegistra čita koordinate postaja leda iz registra letvi
// (gocop.db); postaja bez koordinata se preskače.
func TockeIzRegistra(registar *sql.DB, postavke func() Postavke) func() ([]Tocka, error) {
	return func() ([]Tocka, error) {
		var out []Tocka
		for _, po := range postavke().Postaje {
			var lat, lon sql.NullFloat64
			err := registar.QueryRow(`SELECT latitude, longitude FROM stations WHERE code = ?`, po.Kod).Scan(&lat, &lon)
			if errors.Is(err, sql.ErrNoRows) || (err == nil && !(lat.Valid && lon.Valid)) {
				continue
			}
			if err != nil {
				return nil, fmt.Errorf("led: postaja %s: %w", po.Kod, err)
			}
			out = append(out, Tocka{Code: KodTocke(po.Kod), Lat: lat.Float64, Lon: lon.Float64})
		}
		return out, nil
	}
}
