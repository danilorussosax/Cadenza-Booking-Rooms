#import "metadati.typ": progetto, link-file

#let notte = rgb("#0b172d")
#let inchiostro = rgb("#12233c")
#let secondario = rgb("#506079")
#let verde = rgb("#007665")
#let menta = rgb("#8ff0d7")
#let salvia = rgb("#e5f5ef")
#let blu = rgb("#254d82")
#let cielo = rgb("#edf3fc")
#let ambra = rgb("#895019")
#let sabbia = rgb("#fcf1dd")
#let bordo = rgb("#d9e3ea")
#let carta = rgb("#f8fafc")

#let font-testo = sys.inputs.at("font-testo", default: "Inter")
#let font-titoli = sys.inputs.at("font-titoli", default: "Inter")
#let larghezza = 176mm

#let titolo-etichetta(contenuto, colore: verde) = {
  text(size: 9pt, weight: "bold", fill: colore, upper(contenuto))
}

#let intestazione = [
  #grid(columns: (1fr, auto),
    titolo-etichetta(progetto.titolo),
    titolo-etichetta("Analisi del branch Go", colore: secondario),
  )
  #v(3pt)
  #line(length: 100%, stroke: .65pt + bordo)
]

#let pagina-a-due-cifre(n) = if n < 10 { "0" + str(n) } else { str(n) }

#let piede = context [
  #line(length: 100%, stroke: .65pt + bordo)
  #v(4pt)
  #grid(columns: (1fr, auto),
    text(size: 8.5pt, weight: "bold", fill: secondario, progetto.branch + "  /  " + progetto.commit.slice(0, 7)),
    text(size: 8.5pt, weight: "bold", fill: verde,
      pagina-a-due-cifre(counter(page).get().first()) + " / " + str(counter(page).final().first())),
  )
]

#let capitolo(sezione, titolo, introduzione, in-indice: true) = block(
  width: 100%, breakable: false, below: 25pt,
  stack(dir: ttb, spacing: 13pt,
    titolo-etichetta(sezione),
    heading(level: 1, outlined: in-indice, bookmarked: true, titolo),
    block(width: 100%, text(size: 12pt, fill: secondario, introduzione)),
  ),
)

// Le voci sintetiche aiutano a trovare l’argomento quando il titolo è narrativo.
#let voci-indice = (
  "Dall’host al tenant": [Multi-tenancy],
  "Due richieste, un’aula": [Prenotazioni concorrenti],
  "Scalare senza saturare il DB": [Scalabilità e capacità],
  "Dal rodaggio al SaaS": [Rodaggio e pilota SaaS],
)

#let indice() = context {
  let capitoli = query(heading.where(level: 1, outlined: true))
  block(width: 100%, above: 15pt)[
    #titolo-etichetta("Indice")
    #v(9pt)
    #grid(columns: (1fr, 1fr), column-gutter: 14pt, row-gutter: 14pt,
      ..capitoli.map(voce => {
        let posizione = voce.location()
        let pagina = pagina-a-due-cifre(counter(page).at(posizione).first())
        let nome = voci-indice.at(voce.body.text, default: voce.body)
        link(posizione, grid(columns: (24pt, 1fr),
          text(size: 9pt, fill: verde, weight: "bold", pagina),
          text(size: 10.4pt, weight: "bold", nome),
        ))
      }),
    )
  ]
}

#let segno-tratto(x1, y1, x2, y2, colore, peso: 1.15pt, tratteggio: "solid") = {
  place(top + left, dx: x1 * 1pt, dy: y1 * 1pt,
    line(end: ((x2 - x1) * 1pt, (y2 - y1) * 1pt),
      stroke: (paint: colore, thickness: peso, dash: tratteggio, cap: "round")),
  )
}

#let icona(nome, tinta: verde, sfondo: salvia) = {
  let segmenti = (
    code: ((11,10,6,15),(6,15,11,20),(19,10,24,15),(24,15,19,20),(17,8,13,22)),
    db: ((7,9,7,21),(23,9,23,21),(7,21,11,24),(11,24,19,24),(19,24,23,21),(7,15,11,18),(11,18,19,18),(19,18,23,15)),
    clock: ((15,9,15,15),(15,15,20,17)),
    shield: ((15,6,23,9),(23,9,22,18),(22,18,15,24),(15,24,8,18),(8,18,7,9),(7,9,15,6),(11,15,14,18),(14,18,19,12)),
    browser: ((6,7,24,7),(24,7,24,23),(24,23,6,23),(6,23,6,7),(6,12,24,12),(9,9,11,9)),
    chart: ((7,7,7,23),(7,23,24,23),(10,19,14,15),(14,15,18,17),(18,17,23,10)),
    file: ((9,6,18,6),(18,6,22,10),(22,10,22,24),(22,24,9,24),(9,24,9,6),(12,14,19,14),(12,18,19,18)),
    mail: ((6,9,24,9),(24,9,24,21),(24,21,6,21),(6,21,6,9),(6,9,15,16),(15,16,24,9)),
    branch: ((15,7,15,15),(7,15,23,15),(7,15,7,22),(23,15,23,22)),
  )
  box(width: 30pt, height: 30pt, radius: 8pt, fill: sfondo)[
    #for tratto in segmenti.at(nome) {
      segno-tratto(..tratto, tinta)
    }
    #if nome == "clock" {
      place(dx: 6pt, dy: 6pt, circle(radius: 9pt, stroke: 1.15pt + tinta))
    }
    #if nome == "db" {
      place(dx: 7pt, dy: 6pt, ellipse(width: 16pt, height: 7pt, stroke: 1.15pt + tinta))
    }
    #if nome == "branch" {
      for (x,y) in ((13,5),(5,20),(21,20)) {
        place(dx: x * 1pt, dy: y * 1pt, circle(radius: 2pt, stroke: 1.15pt + tinta, fill: sfondo))
      }
    }
  ]
}

#let punto(titolo, corpo, simbolo, denso: false) = block(width: 100%, breakable: false, below: if denso { 15pt } else { 21pt })[
  #grid(columns: (30pt, 1fr), gutter: 12pt,
    icona(simbolo),
    [
      #stack(dir: ttb, spacing: 8pt,
        text(size: 14pt, weight: "bold", titolo),
        block(width: 100%, corpo),
      )
    ],
  )
]

#let riquadro(titolo, corpo, tono: "verde", denso: false) = {
  let (fondo, accento) = (verde: (salvia, verde), blu: (cielo, blu), ambra: (sabbia, ambra)).at(tono)
  block(width: 100%, fill: fondo, radius: 8pt,
    inset: (x: 15pt, y: if denso { 9pt } else { 14pt }), above: 6pt, below: if denso { 9pt } else { 15pt }, breakable: false)[
      #text(size: 10.8pt, weight: "bold", fill: accento, titolo)
      #v(6pt)
      #text(size: 11pt, corpo)
  ]
}

#let passaggi(..voci) = {
  for (i, (titolo, corpo)) in voci.pos().enumerate() {
    block(width: 100%, below: 19pt, breakable: false, grid(columns: (25pt, 1fr), gutter: 12pt,
      box(width: 25pt, height: 25pt, fill: salvia, radius: 6pt,
        align(center + horizon, text(fill: verde, weight: "bold", str(i + 1)))),
      stack(dir: ttb, spacing: 7pt,
        text(size: 12pt, weight: "bold", titolo),
        block(width: 100%, text(size: 11pt, corpo)),
      ),
    ))
  }
}

#let matrice(colonne, testate, ..righe, compatta: false, denso: false) = {
  let celle = righe.pos().map(riga => riga.enumerate().map(((i, voce)) => {
    if i == 0 { strong(voce) } else { voce }
  })).flatten()
  set text(size: 10.6pt)
  set par(leading: if denso { 4.5pt } else { 5.2pt })
  block(width: 100%, above: 5pt, below: 17pt, table(
    columns: colonne,
    stroke: none,
    inset: (x: 9pt, y: if denso { 7pt } else if compatta { 8.5pt } else { 12pt }),
    fill: (_, y) => if y == 0 { notte } else if calc.odd(y) { white } else { rgb("#eff4f8") },
    table.header(..testate.map(voce => text(fill: white, weight: "bold", voce))),
    ..celle,
  ))
}

#let fonti(..riferimenti, compatte: false) = [
  #v(1fr)
  #block(width: 100%, above: 11pt, breakable: false)[
    #titolo-etichetta("Riferimenti nel repository")
    #v(5pt)
    #grid(columns: if compatte { (1fr, 1fr) } else { (1fr,) },
      column-gutter: 14pt, row-gutter: 3pt,
      ..riferimenti.pos().map(((titolo, percorso)) => {
        text(size: 9pt, fill: blu, link(link-file(percorso), titolo))
      }),
    )
  ]
]
