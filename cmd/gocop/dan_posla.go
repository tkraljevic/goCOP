package main

import (
	"context"
	"database/sql"
	"log"
	"time"

	"gocop/internal/db"
)

// Imena dnevnih poslova u tablici dan_posla.
const (
	posaoSvjezaArhiva   = "svjeza_arhiva"
	posaoBrisanjeJavnih = "brisanje_javnih"
	posaoDaniDogadaja   = "dani_dogadaja"
	posaoPaketAnalize   = "paket_analize"
)

// pamcenjeDana drži dan zadnjeg završenog dnevnog posla u glavnoj bazi.
// Kućni server se ponovno pokreće svaku noć u 4:00, a dan samo u memoriji
// tada se izgubi i posao se isti dan ponovi. Nil pamćenje ne pamti ništa.
type pamcenjeDana struct {
	baza  *sql.DB
	posao string
}

func novoPamcenjeDana(baza *sql.DB, posao string) *pamcenjeDana {
	if baza == nil {
		return nil
	}
	return &pamcenjeDana{baza: baza, posao: posao}
}

// procitaj vrati zapamćeni dan; uz grešku prazan, pa posao radi kao prije
// pamćenja
func (p *pamcenjeDana) procitaj(ctx context.Context) string {
	if p == nil {
		return ""
	}
	dan, err := db.DanPosla(ctx, p.baza, p.posao)
	if err != nil {
		log.Printf("%s: dan zadnjeg posla nije pročitan: %v", p.posao, err)
	}
	return dan
}

// zapisi zapamti dan završenog posla; greška ide samo u dnevnik
func (p *pamcenjeDana) zapisi(ctx context.Context, dan string) {
	if p == nil {
		return
	}
	if err := db.UpisiDanPosla(ctx, p.baza, p.posao, dan, time.Now()); err != nil {
		log.Printf("%s: dan posla nije zapamćen: %v", p.posao, err)
	}
}
