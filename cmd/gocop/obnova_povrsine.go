package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"gocop/internal/ledger"
	"gocop/internal/peers"
	"gocop/internal/repository"
)

// primljeno je što čvor radi s verzijama koje su razmjena, COP paket ili
// arhiva upravo upisali u knjigu (OnApplied): izdanja prognoze i arhive idu
// svojim putem, a sve na površinu. Obnova površine (obnoviPovrsinu) ovdje ne
// ide: prolazi sve verzije očitanja u knjizi, pa bi usporila svaku razmjenu i
// uvoz, a paket koji ne prođe ionako čeka među nedovršenima i ponavlja se s
// idućom primjenom. Prije površine odbijaju se zastarjele izmjene računa i usklađuju
// računi kojima je uprava istekla; računi na kojima to ne uspije preskaču se.
func primljeno(ctx context.Context, baza *sql.DB, rec *ledger.Recorder, potpis repository.PotpisMreze, arhiva *razmjenaArhive, versions []ledger.Version) error {
	primateljPrognoze.primi(versions)
	if arhiva != nil {
		arhiva.primljeno(versions)
	}
	odbijZastarjele(ctx, baza, rec, potpis, versions)
	ctx = uskladiIstekle(ctx, baza, rec, potpis)
	err := repository.ApplyVersions(ctx, baza, rec, versions)
	if errors.Is(err, repository.ErrBezRoditelja) {
		return fmt.Errorf("%w: %w", peers.ErrBezOslonca, err)
	}
	return err
}

// odbijZastarjele na računalu s ključem mreže odbija primljene izmjene računa koje bi
// vratile odbijenu ili zamijenjenu lozinku ili opet uključile račun, a napisane su
// bez znanja o odluci. Greška ide u dnevnik, a primjena se nastavlja bez računa na
// kojima nije uspjelo: njih još jednom pokuša uskladiIstekle, pa svaka iduća primjena.
func odbijZastarjele(ctx context.Context, baza *sql.DB, rec *ledger.Recorder, potpis repository.PotpisMreze, versions []ledger.Version) {
	if err := repository.OdbijZastarjele(ctx, baza, rec, potpis, versions); err != nil {
		log.Printf("Prava: primljene izmjene računa nisu uspoređene s odlukama: %v", err)
	}
}

// uskladiIstekle na računalu s ključem mreže odbija promjene prava koje su čekale
// na računima kojima je uprava istekla, i dovrši usporedbu primljenih izmjena računa s
// odlukama koja je zapela. Mora biti prije svake obnove i primjene. Vraća kontekst uz
// koji one preskaču račune koji se nisu dali uskladiti, a kad zapne sama baza, sve
// račune. Razlog ide u dnevnik, a ostali zapisi, npr. vodostaji, primjenjuju se i tada.
func uskladiIstekle(ctx context.Context, baza *sql.DB, rec *ledger.Recorder, potpis repository.PotpisMreze) context.Context {
	err := repository.UskladiIstekleUprave(ctx, baza, rec, potpis)
	if err != nil {
		log.Printf("Prava: neki računi nisu usklađeni s odlukama, pa se preskaču: %v", err)
	}
	return repository.BezNeuskladjenih(ctx, err)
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

// popraviVremena popravi zapise s vremenom koje se ne da pročitati. U
// dnevnik idu samo tablice, brojevi i oznake zapisa. Greška u tablicama ne
// zaustavlja pokretanje. Vraća samo onu zbog koje se s pokretanjem ne smije
// nastaviti (repository.ErrNastanakNijePopravljen).
func popraviVremena(ctx context.Context, baza *sql.DB, rec *ledger.Recorder) error {
	p, err := repository.PopraviNecitljivaVremena(ctx, baza, rec)
	if opis := p.String(); opis != "" {
		log.Printf("Popravak nečitljivih vremena, zapisa po tablici: %s", opis)
	}
	if errors.Is(err, repository.ErrNastanakNijePopravljen) {
		return err
	}
	if err != nil {
		log.Printf("Popravak nečitljivih vremena nije dovršen, pokušat će se iznova pri idućem pokretanju: %v", err)
	}
	return nil
}

// obnovaPriPokretanju vraća površinu iz knjige pri pokretanju: zadnju
// verziju svakog zapisa (ReplaySurface), pa zapise kojima površina možda ne
// odgovara knjizi (obnoviPovrsinu). U dnevnik upiše koliko je koje trajalo i
// koliko očitanja ima više verzija, jer ta očitanja obnova primijeni iznova
// pri svakom pokretanju. Ponašanje obnove se ne mijenja. Prije nje usklađuju se
// računi kojima je uprava istekla dok program nije radio; neusklađeni se preskaču.
func obnovaPriPokretanju(ctx context.Context, baza *sql.DB, rec *ledger.Recorder, potpis repository.PotpisMreze) {
	ctx = uskladiIstekle(ctx, baza, rec, potpis)
	pocetak := time.Now()
	n := 0
	vracene, err := repository.ObnoviRacunePrviPut(ctx, baza, func() error {
		opozvane, err := repository.ObnoviDuznostiPrviPut(ctx, baza, func() (err error) {
			n, err = repository.ReplaySurface(ctx, baza, rec)
			return err
		})
		javiOpozvaneDuznosti(opozvane)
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
	oznaciPrazneIspravke(ctx, baza, rec)
}

// oznaciPrazneIspravke miče s čekanja na pregled ispravke koji ne mijenjaju
// ništa (repository.OznaciPrazneIspravke)
func oznaciPrazneIspravke(ctx context.Context, baza *sql.DB, rec *ledger.Recorder) {
	n, err := repository.OznaciPrazneIspravke(ctx, baza, rec)
	if n > 0 {
		log.Printf("Ispravci koji se ne vide: %d ne mijenja ništa, pa ih ne treba pregledati", n)
	}
	if err != nil {
		log.Printf("Ispravci koji se ne vide: oni koji ne mijenjaju ništa nisu svi označeni pregledanima: %v", err)
	}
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
