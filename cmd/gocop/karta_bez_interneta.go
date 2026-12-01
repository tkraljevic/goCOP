package main

import (
	"context"
	"fmt"

	"gocop/internal/models"
	"gocop/internal/peers"
	"gocop/internal/vektorskakarta"
	"gocop/internal/web"
)

// prijaviKartu: karta bez interneta stiže razmjenom u dijelovima, a dok
// traje obrana samo u lokalnoj mreži. Prijenos karte nad mapom karata uz
// bazu prijavi se razmjeni i preda poslužitelju, koji iz njega daje stanje
// na Administraciji › Karte i ključ karta u stanju razmjene. Zove se prije
// Serve, Announce, RunAutoSync i weba. Greška je redak koji main zapiše
// prije izlaza.
func prijaviKartu(server *web.Server, s *peers.Service, dbPath string, uObrani func(context.Context) bool) error {
	p := vektorskakarta.Novi(vektorskakarta.MapaKarata(dbPath), models.VektorskaKartaPrograma, uObrani)
	if err := p.Prijavi(s); err != nil {
		return fmt.Errorf("karta bez interneta: dijelovi karte ne idu razmjenom: %w", err)
	}
	server.SetPrijenosKarte(p)
	return nil
}
