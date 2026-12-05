package main

import (
	"fmt"

	"gocop/internal/peers"
)

// porukaDrugeMreze je tekst kad je mapa podataka ušla u mrežu pod jednim
// imenom protokola, a gocop.toml zadaje drugo: kojoj mreži mapa pripada i
// kako dalje
func porukaDrugeMreze(e *peers.ProtokolDrugeMreze) string {
	return fmt.Sprintf("Program se ne pokreće: ova mapa podataka pripada mreži s imenom protokola „%s”, a u gocop.toml piše [sync] protokol = „%s”. Ispravi postavku ili pokreni goCOP s drugom mapom podataka.", e.Upisan, e.Postavka)
}

// porukaImenaProtokola je tekst kad [sync] protokol nije ispravno ime. Ime
// se ne ponavlja, jer može biti prazno ili s nevidljivim znakovima.
const porukaImenaProtokola = "Program se ne pokreće: [sync] protokol u gocop.toml smije imati najviše 32 znaka, samo mala slova, brojke i crtice, a crticu samo između slova ili brojki, npr. „gocop” ili „gocop-sim”. Ispravi postavku."
