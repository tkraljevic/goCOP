package main

import (
	"database/sql"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"gocop/internal/led"
	"gocop/internal/models"
)

// greskaArhiveLeda bilježi grešku čitanja temperature vode iz arhive u
// dnevnik programa, najviše jednom dok traje ista greška.
type greskaArhiveLeda struct {
	mu     sync.Mutex
	zadnja string
}

func (g *greskaArhiveLeda) javi(err error) {
	tekst := err.Error()
	g.mu.Lock()
	isti := g.zadnja == tekst
	if !isti {
		g.zadnja = tekst
	}
	g.mu.Unlock()
	if !isti {
		log.Printf("led: temperatura vode iz arhive: %s", tekst)
	}
}

func (g *greskaArhiveLeda) ocisti() {
	g.mu.Lock()
	g.zadnja = ""
	g.mu.Unlock()
}

// vodaZaLed čita temperature vode za postaje leda (Odluke (7. 12. 2026.)):
// upis na letvi i telemetriju iz očitanja u registru, dnevne vrijednosti
// HIS2000 i pohranjenu telemetriju iz arhive, a za postaju sa susjedom i
// njegove, s najslabijim rangom. Arhiva smije biti nil ili nedostupna:
// temperature iz registra uvijek ulaze, a greška arhive ide u dnevnik
// najviše jednom dok traje ista greška.
func vodaZaLed(registar, arhiva *sql.DB) func([]led.Postaja, time.Time) (map[string][]led.MjerenjeVode, error) {
	var greska greskaArhiveLeda
	return func(postaje []led.Postaja, od time.Time) (map[string][]led.MjerenjeVode, error) {
		out := map[string][]led.MjerenjeVode{}
		var prvaGreska error
		zapamti := func(err error) {
			if prvaGreska == nil {
				prvaGreska = err
			}
		}
		for _, p := range postaje {
			letve := [][2]string{{p.Kod, ""}}
			if p.Susjed != "" {
				letve = append(letve, [2]string{p.Susjed, imeLetve(registar, p.Susjed)})
			}
			for _, l := range letve {
				m, err := mjerenjaVode(registar, arhiva, l[0], od, l[1], zapamti)
				if err != nil {
					return nil, err
				}
				out[p.Kod] = append(out[p.Kod], m...)
			}
		}
		if prvaGreska != nil {
			greska.javi(prvaGreska)
		} else {
			greska.ocisti()
		}
		return out, nil
	}
}

// mjerenjaVode su mjerenja temperature vode jedne letve. Temperature iz
// registra uvijek ulaze, a arhiva ih samo dopunjuje: ako čitanje arhive
// ne uspije, greška ide kroz naGreskuArhive i ostaju očitanja iz registra.
// Za susjeda (ime nije prazno) svako dobije rang susjeda, a izvor počinje
// imenom letve.
func mjerenjaVode(registar, arhiva *sql.DB, kod string, od time.Time, susjed string, naGreskuArhive func(error)) ([]led.MjerenjeVode, error) {
	m, err := vodaIzOcitanja(registar, kod, od)
	if err != nil {
		return nil, err
	}
	a, err := vodaIzArhive(arhiva, kod, od)
	if err != nil {
		naGreskuArhive(err)
	} else {
		m = append(m, a...)
	}
	if susjed != "" {
		for i := range m {
			m[i].Rang = led.RangSusjed
			m[i].Izvor = susjed + ", " + m[i].Izvor
		}
	}
	return m, nil
}

// vodaIzOcitanja su temperature vode upisane uz očitanje letve: ručni upis
// i uvoz imaju prednost pred telemetrijom. Bez temperature sumnjivog i
// preračunatog ručnog očitanja (models.UvjetMjerenjaUzOcitanje).
func vodaIzOcitanja(registar *sql.DB, kod string, od time.Time) ([]led.MjerenjeVode, error) {
	rows, err := registar.Query(`SELECT r.measured_at, r.temp_c, r.source FROM readings r
		JOIN stations s ON s.id = r.station_id
		WHERE s.code = ? AND r.temp_c IS NOT NULL AND r.measured_at >= ? AND `+models.UvjetMjerenjaUzOcitanje("r"), kod, od.UTC())
	if err != nil {
		return nil, fmt.Errorf("temperatura vode %s: %w", kod, err)
	}
	defer rows.Close()
	var out []led.MjerenjeVode
	for rows.Next() {
		var m led.MjerenjeVode
		var izvor string
		if err := rows.Scan(&m.Kad, &m.Temp, &izvor); err != nil {
			return nil, fmt.Errorf("temperatura vode %s: %w", kod, err)
		}
		m.Rang, m.Izvor = led.RangUpis, "upis na letvi"
		if izvor == "AUTOMATSKI" {
			m.Rang, m.Izvor = led.RangTelemetrija, "telemetrija"
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// vodaIzArhive su dnevne vrijednosti HIS2000 i satna telemetrija iz
// arhive vodostaja; bez arhive ništa.
func vodaIzArhive(arhiva *sql.DB, kod string, od time.Time) ([]led.MjerenjeVode, error) {
	if arhiva == nil {
		return nil, nil
	}
	rows, err := arhiva.Query(`SELECT vrijeme, vrijednost, izvor, korak FROM spoj
		WHERE letva = ? AND velicina = 'temperatura' AND vrijeme >= ?
		AND ((korak = 'dnevni' AND izvor LIKE 'his2000%') OR (korak = 'satni' AND izvor LIKE 'geolux%'))`,
		kod, od.Unix())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []led.MjerenjeVode
	for rows.Next() {
		var kad int64
		var izvor, korak string
		m := led.MjerenjeVode{Rang: led.RangTelemetrija, Izvor: "telemetrija"}
		if err := rows.Scan(&kad, &m.Temp, &izvor, &korak); err != nil {
			return nil, err
		}
		m.Kad = time.Unix(kad, 0)
		if strings.HasPrefix(izvor, "his2000") {
			m.Rang, m.Izvor = led.RangHIS2000, "HIS2000"
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// imeLetve je naziv letve iz registra; bez njega šifra.
func imeLetve(registar *sql.DB, kod string) string {
	var ime string
	if registar.QueryRow(`SELECT name FROM stations WHERE code = ?`, kod).Scan(&ime) != nil || ime == "" {
		return kod
	}
	return ime
}
