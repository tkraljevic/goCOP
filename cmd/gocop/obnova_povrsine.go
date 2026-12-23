package main

import (
	"context"
	"database/sql"
	"log"
	"strings"
	"time"

	"gocop/internal/ledger"
	"gocop/internal/repository"
)

// primljeno je što čvor radi s verzijama koje su razmjena, COP paket ili
// arhiva upravo upisali u knjigu (OnApplied): izdanja prognoze i arhive idu
// svojim putem, a sve na površinu. Obnova površine (obnoviPovrsinu) ovdje ne
// ide: prolazi sve verzije očitanja u knjizi, pa bi usporila svaku razmjenu i
// uvoz, a paket koji ne prođe ionako čeka među nedovršenima i ponavlja se s
// idućom primjenom.
func primljeno(ctx context.Context, baza *sql.DB, rec *ledger.Recorder, arhiva *razmjenaArhive, versions []ledger.Version) error {
	primateljPrognoze.primi(versions)
	if arhiva != nil {
		arhiva.primljeno(versions)
	}
	return repository.ApplyVersions(ctx, baza, rec, versions)
}

// obnoviPovrsinu vraća u tablice zapise koji su stigli razmjenom, a ostali
// samo u knjizi jer se primjena paketa nije dovršila prije gašenja čvora.
// Zove se pri pokretanju, uz ReplaySurface, prije weba i razmjene. Kad nema
// što popraviti, ne piše ništa.
func obnoviPovrsinu(ctx context.Context, baza *sql.DB, rec *ledger.Recorder) {
	o, err := repository.ObnoviPovrsinu(ctx, baza, rec)
	if opis := o.String(); opis != "" {
		log.Printf("Obnova površine: %s", opis)
	}
	if err != nil {
		log.Printf("Obnova površine nije dovršena, pokušat će se iznova pri idućem pokretanju: %v", err)
	}
}

// obnovaPriPokretanju vraća površinu iz knjige pri pokretanju: zadnju
// verziju svakog zapisa (ReplaySurface), pa zapise kojima površina možda ne
// odgovara knjizi (obnoviPovrsinu). U dnevnik upiše koliko je koje trajalo i
// koliko očitanja ima više verzija, jer ta očitanja obnova primijeni iznova
// pri svakom pokretanju. Ponašanje obnove se ne mijenja.
func obnovaPriPokretanju(ctx context.Context, baza *sql.DB, rec *ledger.Recorder) {
	pocetak := time.Now()
	n := 0
	vracene, err := repository.ObnoviRacunePrviPut(ctx, baza, func() (err error) {
		n, err = repository.ReplaySurface(ctx, baza, rec)
		return err
	})
	javiVraceneIzmjene(vracene)
	if err != nil {
		log.Printf("Obnova površine iz knjige (%d zapisa): %v", n, err)
	}
	zadnje := time.Since(pocetak)
	ocitanja, err := ocitanjaSViseVerzija(ctx, baza)
	if err != nil {
		log.Printf("Obnova površine: očitanja s više verzija nisu prebrojena: %v", err)
	}
	pocetak = time.Now()
	obnoviPovrsinu(ctx, baza, rec)
	log.Printf("Obnova površine pri pokretanju: zadnja verzija %d zapisa za %s, ponovna primjena zapisa s više verzija (od toga %d očitanja) za %s",
		n, zadnje.Round(time.Millisecond), ocitanja, time.Since(pocetak).Round(time.Millisecond))
}

// javiVraceneIzmjene upisuje u dnevnik račune kojima je prvo pokretanje
// vratilo izmjenu koju je prije pregazila prijava s drugog računala. Isti
// popis je na Održavanju baze.
func javiVraceneIzmjene(vracene []repository.VracenaIzmjena) {
	for _, v := range vracene {
		if len(v.Vraceno) > 0 {
			log.Printf("Računi: %s ima opet zadnju izmjenu koju je prijava s drugog računala bila pregazila (%s)", v.Ime, strings.Join(v.Vraceno, ", "))
		}
		if v.Pregledati {
			log.Printf("Računi: %s ima potvrđena prava prema starijim podacima; neka ih globalni administrator pregleda", v.Ime)
		}
	}
}

// ocitanjaSViseVerzija broji očitanja s više od jedne verzije u knjizi. Upit
// čita samo indeks (entity, entity_id, version_id).
func ocitanjaSViseVerzija(ctx context.Context, baza *sql.DB) (int, error) {
	var n int
	err := baza.QueryRowContext(ctx, `SELECT COUNT(*) FROM (SELECT entity_id FROM record_versions
		WHERE entity = ? GROUP BY entity_id HAVING COUNT(*) > 1)`, repository.EntityReadings).Scan(&n)
	return n, err
}
