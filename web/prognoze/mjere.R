# Mjere točnosti prognoze vodostaja iz goCOP-a (stranica „O prognozi”).
# Preuzmi izdanja.csv i datoteke provjere unatrag s te stranice u istu mapu kao ovu skriptu, otvori je u RStudiju i klikni Source.
#
# Treba samo osnovni R, bez paketa koje treba instalirati. Iz naredbenog
# retka: Rscript mjere.R <mapa s CSV-ovima>.
#
# Izdanja za cijelu godinu u jednoj datoteci trebaju puno memorije, oko
# 16 GB. Zato ih preuzmi po mjesec u istu mapu: skripta čita datoteku po
# datoteku i od svake zadrži samo dosege koje računa.
#
# Što se računa, po dosegu (koliko sati unaprijed):
#   - RMSE: korijen srednjeg kvadrata pogreške, pogreška = prognoza - izmjereno;
#   - pristranost: srednja pogreška s predznakom (negativno = prognoza preniska);
#   - vještina prema postojanosti: 1 - RMSE / RMSE postojanosti. Postojanost
#     je pretpostavka da voda ostaje kakva je bila u satu izdanja. Pozitivno
#     znači da je prognoza bolja od te pretpostavke;
#   - pokrivenost: udio izmjerenih vrijednosti unutar raspona dolje–gore;
#   - interval score (Gneiting i Raftery, 2007): širina raspona i kazna za
#     svaku izmjerenu vrijednost izvan njega. Manje je bolje;
#   - za poplavne valove: promašaj najavljenog vrha.
# Vodostaji su u cm, protoci u m³/s, pa se svaka veličina računa zasebno.

dosezi <- c(24, 48, 72, 96)

# Raspon prognoze cilja 70 % pokrivenosti, pa je razina intervala 1 - 0,3.
alfa <- 0.3

# Stupci koje skripta čita iz izdanja.csv.
stupci_izdanja <- c("izdano_utc", "letva", "velicina", "ciljni_utc", "doseg_h", "prognoza", "dolje", "gore", "model", "izmjereno")

# Mapa s CSV-ovima: zadana u naredbenom retku, inače mapa skripte, inače radna mapa.
mapa_podataka <- function() {
  argumenti <- commandArgs(trailingOnly = TRUE)
  if (length(argumenti) > 0) return(argumenti[1])
  skripta <- tryCatch(sys.frame(1)$ofile, error = function(e) NULL)
  if (is.null(skripta)) getwd() else dirname(skripta)
}

rmse <- function(e) sqrt(mean(e^2))
pokrivenost <- function(y, dolje, gore) mean(y >= dolje & y <= gore)
interval_score <- function(y, dolje, gore) {
  mean((gore - dolje) + (2 / alfa) * (dolje - y) * (y < dolje) + (2 / alfa) * (y - gore) * (y > gore))
}

# Vrsta stupaca po imenu: tekst, broj ili NULL za stupac koji se ne čita.
# Zadana vrsta štedi memoriju i vrijeme, jer R ne mora pogađati.
vrste_stupaca <- c(izdano_utc = "character", ciljni_utc = "character", letva = "character",
                   velicina = "character", model = "character", vrsta = "character", val = "character",
                   doseg_h = "numeric", prognoza = "numeric", dolje = "numeric", gore = "numeric",
                   izmjereno = "numeric", postojanost = "numeric", vrh_prognoze = "numeric",
                   iz_krivulje = "NULL")

# CSV iz goCOP-a: točka-zarez, decimalna točka, UTF-8 s oznakom na početku.
citaj <- function(put) {
  veza <- file(put, encoding = "UTF-8-BOM")
  zaglavlje <- gsub("\"", "", strsplit(readLines(veza, n = 1, warn = FALSE), ";", fixed = TRUE)[[1]])
  close(veza)
  vrste <- unname(vrste_stupaca[zaglavlje])
  read.table(put, sep = ";", header = TRUE, dec = ".", quote = "\"", comment.char = "",
             na.strings = c("", "NA"), fileEncoding = "UTF-8-BOM", colClasses = vrste,
             stringsAsFactors = FALSE, check.names = FALSE)
}

# Postojanost za izdanje je izmjerena vrijednost u satu izdanja. U izdanja.csv
# i nizovima valova nema je kao stupca, pa se traži redak istog niza čiji je
# ciljni sat baš taj sat izdanja.
dodaj_postojanost <- function(d, niz) {
  ima <- !is.na(d$izmjereno)
  kljuc_cilja <- do.call(paste, c(d[ima, niz, drop = FALSE], list(d$ciljni_utc[ima])))
  kljuc_izdanja <- do.call(paste, c(d[niz], list(d$izdano_utc)))
  d$postojanost <- d$izmjereno[ima][match(kljuc_izdanja, kljuc_cilja)]
  d
}

# Mjere po skupini (npr. veličina i model) i dosegu. Vještina se računa samo
# na slučajevima za koje se zna i postojanost (n_postojanosti), da obje
# strane imaju iste.
ocijeni <- function(d, skupine) {
  d <- d[!is.na(d$prognoza) & !is.na(d$izmjereno) & d$doseg_h %in% dosezi, , drop = FALSE]
  if (nrow(d) == 0) return(NULL)
  skupine <- intersect(skupine, names(d))
  ima_raspon <- all(c("dolje", "gore") %in% names(d))
  dijelovi <- split(d, d[c(skupine, "doseg_h")], drop = TRUE)
  redci <- lapply(dijelovi, function(x) {
    e <- x$prognoza - x$izmjereno
    red <- x[1, c(skupine, "doseg_h"), drop = FALSE]
    red$n <- nrow(x)
    red$pristranost <- round(mean(e), 1)
    red$rmse <- round(rmse(e), 1)
    sp <- !is.na(x$postojanost)
    red$n_postojanosti <- sum(sp)
    red$rmse_postojanosti <- if (any(sp)) round(rmse(x$postojanost[sp] - x$izmjereno[sp]), 1) else NA
    red$vjestina_posto <- if (any(sp)) round(100 * (1 - rmse(e[sp]) / rmse(x$postojanost[sp] - x$izmjereno[sp]))) else NA
    if (ima_raspon) {
      r <- !is.na(x$dolje) & !is.na(x$gore)
      red$pokrivenost_posto <- if (any(r)) round(100 * pokrivenost(x$izmjereno[r], x$dolje[r], x$gore[r])) else NA
      red$interval_score <- if (any(r)) round(interval_score(x$izmjereno[r], x$dolje[r], x$gore[r]), 1) else NA
    }
    red
  })
  out <- do.call(rbind, redci)
  out <- out[do.call(order, out[c(skupine, "doseg_h")]), , drop = FALSE]
  rownames(out) <- NULL
  out
}

# Promašaj najavljenog vrha poplavnog vala: najviša prognoza unutar ±24 h od
# vrha minus izmjereni vrh, po rijeci i dosegu. MAE je srednja pogreška bez
# predznaka, a postojanost ista mjera za vodu koja ostaje na satu izdanja.
promasaj_vrha <- function(s) {
  v <- s[s$vrsta == "vrh" & !is.na(s$vrh_prognoze) & !is.na(s$izmjereno) & s$doseg_h %in% dosezi, , drop = FALSE]
  if (nrow(v) == 0) return(NULL)
  v$rijeka <- sub("-.*", "", v$val)
  skupine <- intersect(c("rijeka", "model"), names(v))
  dijelovi <- split(v, v[c(skupine, "doseg_h")], drop = TRUE)
  out <- do.call(rbind, lapply(dijelovi, function(x) {
    e <- x$vrh_prognoze - x$izmjereno
    sp <- !is.na(x$postojanost)
    red <- x[1, c(skupine, "doseg_h"), drop = FALSE]
    red$valova <- length(unique(x$val))
    red$pristranost <- round(mean(e), 1)
    red$mae <- round(mean(abs(e)), 1)
    red$rmse <- round(rmse(e), 1)
    red$n_postojanosti <- sum(sp)
    red$mae_postojanosti <- if (any(sp)) round(mean(abs(x$postojanost[sp] - x$izmjereno[sp])), 1) else NA
    red
  }))
  out <- out[do.call(order, out[c(skupine, "doseg_h")]), , drop = FALSE]
  rownames(out) <- NULL
  out
}

# Datoteke iz mape: CSV-ovi i ZIP-ovi s izdanjima i provjerom unatrag. Vrsta
# se prepoznaje po stupcima, ne po imenu, jer preuzeta datoteka dobije i datum.
datoteke_iz <- function(mapa) {
  imena <- list.files(mapa, pattern = "^(izdanja|hindcast).*\\.(csv|zip)$", full.names = TRUE)
  csv <- imena[grepl("\\.csv$", imena)]
  for (zip in imena[grepl("\\.zip$", imena)]) {
    raspakirano <- file.path(tempdir(), sub("\\.zip$", "", basename(zip)))
    utils::unzip(zip, exdir = raspakirano)
    u_zipu <- list.files(raspakirano, pattern = "\\.csv$", full.names = TRUE, recursive = TRUE)
    if (length(u_zipu) == 0) cat("U", basename(zip), "nema nijednog CSV-a.\n")
    csv <- c(csv, u_zipu)
  }
  csv
}

vrsta_datoteke <- function(stupci) {
  if (all(c("vrsta", "vrh_prognoze") %in% stupci)) return("valovi_sazetak")
  if (all(c("val", "izdano_utc", "prognoza") %in% stupci)) return("valovi_nizovi")
  if (all(c("izdano_utc", "postojanost") %in% stupci)) return("provjera")
  if (all(stupci_izdanja %in% stupci)) return("izdanja")
  ""
}

# „1 redak”, „2 retka”, „5 redaka”
redaka <- function(n) {
  if (n %% 10 == 1 && n %% 100 != 11) return("redak")
  if (n %% 10 %in% 2:4 && !(n %% 100 %in% 12:14)) return("retka")
  "redaka"
}

ispisi <- function(naslov, tablica) {
  if (is.null(tablica) || nrow(tablica) == 0) return(invisible())
  cat("\n", naslov, "\n", sep = "")
  print(tablica, row.names = FALSE)
}

# Preuzimanja izdanja koja se preklapaju, a mjerenja imaju do istog sata i
# isto vrijeme datoteke: ne zna se koje je novije, pa se uzima prvo po imenu.
upozori_na_isto_vrijeme <- function(izdanja, poredak) {
  for (p in unique(poredak[duplicated(poredak)])) {
    ista <- izdanja[poredak == p]
    kljucevi <- lapply(ista, function(x) paste(x$izdano_utc, x$letva, x$velicina, x$ciljni_utc))
    if (!any(duplicated(unlist(lapply(kljucevi, unique))))) next
    cat("Upozorenje: ", paste(names(ista), collapse = ", "), " se preklapaju, a ne vidi se koje je novije ",
        "preuzimanje. Gdje se razlikuju, uzimam ", names(ista)[1], ". Obriši starije preuzimanje iz mape.\n", sep = "")
  }
}

# Sati koje je preuzimanje ostavilo prazne, iako ima mjerenja te letve i
# veličine i poslije njih: izvoz ih je izostavio kao kvar mjernog uređaja.
# Takav sat ne smije ući u račun ni iz jednog preuzimanja, bez obzira na
# redoslijed, jer je u starijem možda bio prije nego što je kvar označen.
prazni_sati <- function(x) {
  niz <- paste(x$letva, x$velicina)
  zadnji <- ave(ifelse(is.na(x$izmjereno), "", x$ciljni_utc), niz, FUN = max)
  unique(paste(niz, x$ciljni_utc)[is.na(x$izmjereno) & x$ciljni_utc < zadnji])
}

mapa <- mapa_podataka()
cat("Mapa s podacima:", normalizePath(mapa), "\n")
skupljeno <- list(izdanja = list(), provjera = list(), valovi_sazetak = list(), valovi_nizovi = list())
procitano <- character()
for (put in datoteke_iz(mapa)) {
  # Ista datoteka preuzeta dvaput (npr. „hindcast_valovi_sazetak (1).csv”)
  # broji se jednom.
  otisak <- unname(tools::md5sum(put))
  if (otisak %in% procitano) {
    cat("Preskačem ", basename(put), ": ista je kao ", names(procitano)[procitano == otisak][1], ".\n", sep = "")
    next
  }
  procitano[basename(put)] <- otisak
  d <- citaj(put)
  vrsta <- vrsta_datoteke(names(d))
  if (vrsta == "") {
    cat("Preskačem ", basename(put), ": stupci nisu ni izdanja ni provjere unatrag.\n", sep = "")
    next
  }
  cat("Čitam ", basename(put), " (", nrow(d), " ", redaka(nrow(d)), ")\n", sep = "")
  # Izdanja imaju svaki sat do četiri dana unaprijed, nekoliko milijuna
  # redaka na mjesec. Zadržavaju se samo dosezi koji se računaju i sat
  # izdanja, iz kojeg se uzima postojanost.
  if (vrsta == "izdanja") d <- d[d$doseg_h %in% c(0, dosezi), , drop = FALSE]
  # Vrijeme datoteke je vrijeme preuzimanja, ali kopiranje ga može
  # promijeniti, pa odlučuje tek kad sadržaj ne kaže koje je preuzimanje novije.
  attr(d, "preuzeto") <- file.mtime(put)
  skupljeno[[vrsta]][[basename(put)]] <- d
}
if (all(lengths(skupljeno) == 0)) {
  stop("U mapi ", normalizePath(mapa), " nema izdanja.csv ni datoteka provjere unatrag. ",
       "Preuzmi ih sa stranice „O prognozi” u istu mapu kao skriptu.")
}

rezultat <- list()
if (length(skupljeno$izdanja) > 0) {
  # Ista izdana vrijednost u dva preuzimanja koja se preklapaju računa se
  # jednom, iz novijeg preuzimanja: ono ima mjerenja koja su stigla poslije.
  # Novije je preuzimanje s mjerenjem do kasnijeg sata; vrijeme datoteke
  # odlučuje samo kad su oba do istog sata. Sat koji je bilo koje preuzimanje
  # ostavilo prazno kao kvar prazan je u svima (prazni_sati).
  izdanja <- skupljeno$izdanja
  do_sata <- sapply(izdanja, function(x) max(c("", x$ciljni_utc[!is.na(x$izmjereno)])))
  preuzeto <- sapply(izdanja, function(x) as.numeric(attr(x, "preuzeto")))
  upozori_na_isto_vrijeme(izdanja, paste(do_sata, preuzeto))
  d <- do.call(rbind, unname(izdanja[order(do_sata, preuzeto, decreasing = TRUE)]))
  d <- d[!duplicated(paste(d$izdano_utc, d$letva, d$velicina, d$ciljni_utc)), , drop = FALSE]
  # Isti sat ima jedno izmjereno, iz najnovijeg preuzimanja koje ga ima, i
  # kad ga je starije preuzimanje dalo uz drugo izdanje.
  sat <- paste(d$letva, d$velicina, d$ciljni_utc)
  d$izmjereno <- d$izmjereno[match(sat, sat)]
  d$izmjereno[sat %in% unlist(lapply(izdanja, prazni_sati))] <- NA
  d <- dodaj_postojanost(d, c("letva", "velicina"))
  rezultat$izdanja <- ocijeni(d, c("velicina", "model"))
  rezultat$izdanja_po_letvi <- ocijeni(d, c("velicina", "letva"))
  ispisi("Izdane prognoze (izdanja.csv), sve letve zajedno:", rezultat$izdanja)
  ispisi("Izdane prognoze po letvi:", rezultat$izdanja_po_letvi)
}
if (length(skupljeno$provjera) > 0) {
  d <- do.call(rbind, unname(skupljeno$provjera))
  rezultat$provjera <- ocijeni(d, "velicina")
  rezultat$provjera_po_letvi <- ocijeni(d, c("velicina", "letva"))
  ispisi("Provjera unatrag, sve letve zajedno:", rezultat$provjera)
  ispisi("Provjera unatrag po letvi:", rezultat$provjera_po_letvi)
}
if (length(skupljeno$valovi_sazetak) > 0) {
  s <- do.call(rbind, unname(skupljeno$valovi_sazetak))
  rezultat$promasaj_vrha <- promasaj_vrha(s)
  ispisi("Poplavni valovi, promašaj najavljenog vrha (cm):", rezultat$promasaj_vrha)
  kroz <- s[s$vrsta == "kroz", , drop = FALSE]
  if (nrow(kroz) > 0) {
    kroz$rijeka <- sub("-.*", "", kroz$val)
    rezultat$kroz_val <- ocijeni(kroz, c("rijeka", "model"))
    ispisi("Poplavni valovi, pogreška kroz cijeli val:", rezultat$kroz_val)
  }
}
if (length(skupljeno$valovi_nizovi) > 0) {
  n <- dodaj_postojanost(do.call(rbind, unname(skupljeno$valovi_nizovi)), c("val", "letva"))
  n$rijeka <- sub("-.*", "", n$val)
  rezultat$nizovi_valova <- ocijeni(n, "rijeka")
  ispisi("Poplavni valovi, svako izdanje kroz val (nizovi):", rezultat$nizovi_valova)
}
nazivi <- c(izdanja = "izdanja.csv", provjera = "provjera unatrag", valovi_sazetak = "sažetak valova",
            valovi_nizovi = "nizovi valova")
if (any(lengths(skupljeno) == 0)) {
  cat("\nNije nađeno:", paste(nazivi[names(skupljeno)[lengths(skupljeno) == 0]], collapse = ", "), "\n")
}
cat("\nTablice su i u varijabli `rezultat`, npr. View(rezultat$izdanja).\n")
