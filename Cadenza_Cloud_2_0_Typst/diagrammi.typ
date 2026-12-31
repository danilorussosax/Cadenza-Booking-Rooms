#import "stile.typ": *

// Coordinate in punti relative al riquadro di ciascun diagramma.
#let posa(x, y, contenuto) = place(top + left, dx: x * 1pt, dy: y * 1pt, contenuto)

#let tratto(x1, y1, x2, y2, tinta: verde, peso: 1.15pt, tratteggio: "solid") = {
  segno-tratto(x1, y1, x2, y2, tinta, peso: peso, tratteggio: tratteggio)
}

#let freccia(x1, y1, x2, y2, tinta: verde) = {
  // Il segmento principale è orizzontale o verticale.
  let dx = if x2 == x1 { 0 } else if x2 > x1 { 1 } else { -1 }
  let dy = if y2 == y1 { 0 } else if y2 > y1 { 1 } else { -1 }
  tratto(x1, y1, x2, y2, tinta: tinta)
  tratto(x2, y2, x2 - 5 * dx + 3 * dy, y2 - 5 * dy - 3 * dx, tinta: tinta)
  tratto(x2, y2, x2 - 5 * dx - 3 * dy, y2 - 5 * dy + 3 * dx, tinta: tinta)
}

#let nodo(titolo, corpo, simbolo, tono: "neutro", larg: 234pt, alt: 56pt) = {
  let (fondo, tinta) = (neutro: (white, verde), attivo: (salvia, verde),
    dati: (cielo, blu), previsto: (sabbia, ambra)).at(tono)
  box(width: larg, height: alt, fill: fondo, stroke: .65pt + bordo, radius: 8pt)[
    #posa(8, 9, icona(simbolo, tinta: tinta, sfondo: if tono == "neutro" { salvia } else { white }))
    #posa(45, 9, block(width: larg - 53pt)[
      #text(size: 11pt, weight: "bold", titolo)
      #v(2pt)
      #text(size: 9.2pt, fill: secondario, corpo)
    ])
  ]
}

#let mappa-processi() = block(width: 100%, height: 455pt, breakable: false, below: 12pt)[
  #posa(0, 0, nodo([React / PWA], [Interfaccia utenti e amministratori], "browser", alt: 52pt))
  #posa(0, 73, nodo([Core Go · :3100], [API HTTP, autenticazione, dominio], "code", tono: "attivo"))
  #freccia(117, 52, 117, 73)
  #posa(126, 54, text(size: 8.6pt, weight: "bold", fill: secondario)[HTTPS / API JSON])

  #posa(0, 167, nodo([Registro piattaforma], [Host, stato, DB e versione schema], "db", tono: "dati"))
  #posa(265, 167, nodo([Database degli istituti], [Uno per tenant. Dominio e outbox], "db", tono: "dati"))
  #freccia(117, 129, 117, 167)
  #tratto(234, 101, 382, 101)
  #freccia(382, 101, 382, 167)

  #posa(0, 271, nodo([Worker], [Claim outbox, retry, invio SMTP], "mail", tono: "attivo"))
  #posa(265, 271, nodo([Processor], [Export XLSX periodico se attivo], "file", tono: "attivo"))
  #tratto(117, 271, 117, 248)
  #tratto(117, 248, 350, 248)
  #freccia(350, 248, 350, 223)
  #freccia(416, 271, 416, 223)
  #posa(0, 337, text(size: 9.7pt, fill: secondario)[Worker e Processor usano anche il registro per elencare gli istituti attivi.])

  #posa(0, 390, nodo([Gateway · :3101], [Scheletro con sonda di liveness], "branch", tono: "previsto"))
  #posa(265, 390, nodo([Control Plane · :3102], [API di provisioning e moduli], "shield", tono: "attivo"))
]

#let esempio-concorrenza() = block(width: 100%, height: 233pt,
  fill: white, stroke: .65pt + bordo, radius: 8pt, breakable: false, below: 16pt)[
  #for (x, nome) in ((92, "Richiesta A"), (236, "Richiesta B"), (410, "PostgreSQL")) {
    posa(x - 53, 14, box(width: 106pt, height: 25pt, fill: cielo, radius: 6pt,
      align(center + horizon, text(fill: blu, size: 10pt, weight: "bold", nome))))
    tratto(x, 41, x, 214, tinta: bordo, peso: .85pt, tratteggio: "dashed")
  }
  #freccia(92, 69, 410, 69)
  #posa(126, 53, text(fill: verde, size: 9pt, weight: "bold")[Valida e scrive lo slot])
  #freccia(236, 106, 410, 106)
  #posa(260, 90, text(fill: verde, size: 9pt, weight: "bold")[Stesso slot])
  #freccia(410, 144, 92, 144)
  #posa(115, 128, text(fill: verde, size: 9pt, weight: "bold")[Commit A · prenotazione creata])
  #freccia(410, 192, 236, 192, tinta: ambra)
  #posa(248, 174, text(fill: ambra, size: 8.8pt, weight: "bold")[Conflitto per B dopo la verifica])
]

#let flusso-email() = block(width: 100%, height: 63pt, below: 14pt, breakable: false)[
  #posa(0, 0, nodo([Scrittura], [Il Core registra la mail in outbox], "code", tono: "attivo", larg: 157pt, alt: 63pt))
  #posa(171, 0, nodo([Claim], [Il Worker preleva un batch dovuto], "db", tono: "dati", larg: 157pt, alt: 63pt))
  #posa(342, 0, nodo([Esito], [SMTP, retry o hard bounce], "mail", tono: "attivo", larg: 157pt, alt: 63pt))
  #freccia(157, 31, 171, 31)
  #freccia(328, 31, 342, 31)
]

#let valori-pool(..voci) = block(width: 100%, below: 9pt, breakable: false,
  grid(columns: (1fr, 1fr, 1fr), gutter: 14pt,
    ..voci.pos().map(((valore, descrizione)) => block(
      width: 100%, height: 83pt, fill: salvia, radius: 8pt, inset: (x: 13pt, y: 7pt),
      [
        #text(font: font-titoli, weight: "semibold", size: 31pt, fill: verde, valore)
        #v(1pt)
        #text(size: 9.3pt, fill: secondario, descrizione)
      ],
    )),
  ),
)
