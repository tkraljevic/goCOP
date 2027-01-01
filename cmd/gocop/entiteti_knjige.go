package main

import (
	"gocop/internal/ledger"
	"gocop/internal/peers"
	"gocop/internal/prognoza"
	"gocop/internal/repository"
)

// postaviEntitete kaže knjizi što ovaj program zna: verzija nepoznatog
// entiteta ili novije sheme se sprema i prenosi dalje, ali se javlja da treba
// nadogradnja. Potpisanim zapisima i paketima prognoze polja se ne prenose iz
// starih verzija (potpis pokriva samo ono što je potpisano, paket je
// neproziran).
func postaviEntitete() {
	ledger.PoznatiEntiteti(append(repository.PoznatiEntiteti(),
		peers.EntityPeers, peers.EntityMemberships, peers.EntityZahtjeviObnove, peers.EntityObavijestiRoka, peers.EntityDogadjajiKljuca,
		prognoza.EntitetIzdanja, prognoza.EntitetModela, EntitetArhive)...)
	ledger.BezPrijenosaPolja(peers.EntityMemberships, peers.EntityOvlasti, peers.EntityOpozivi, peers.EntityZahtjeviObnove,
		prognoza.EntitetIzdanja, prognoza.EntitetModela, repository.EntityPotvrdePrava)
}
