#import "metadati.typ": progetto, link-commit
#import "stile.typ": *

#let copertina() = [
  #set page("a4", margin: 0pt, fill: notte)
  #place(top + left, dx: 0pt, dy: 335pt, image("/assets/copertina.jpg", width: 210mm, alt: "Modello di un conservatorio con aule prova collegate a un server"))
  #place(top + left, dx: 48pt, dy: 52pt, line(length: 176mm, stroke: .6pt + rgb("#28435d")))
  #place(top + left, dx: 48pt, dy: 68pt, titolo-etichetta("Cadenza Booking Rooms", colore: menta))
  #place(top + right, dx: -48pt, dy: 68pt, titolo-etichetta("Studio tecnico", colore: menta))
  #for (i, riga) in progetto.titolo-righe.enumerate() {
    place(top + left, dx: 48pt, dy: (109 + i * 69) * 1pt,
      text(fill: white, size: 76pt, font: font-titoli, weight: "semibold", riga),
    )
  }
  #place(top + left, dx: 48pt, dy: 277pt)[
    #set text(fill: rgb("#dbe8f4"), size: 17pt)
    #stack(dir: ttb, spacing: 5pt, ..progetto.descrizione-copertina)
  ]
  #place(top + left, dx: 48pt, dy: 720pt, block(
    width: 176mm, height: 68pt, radius: 10pt, fill: rgb("#14283e"), inset: 14pt,
    grid(columns: (172pt, 1fr, auto),
      [#titolo-etichetta("Branch", colore: menta) #v(5pt) #text(size: 13pt, fill: white, weight: "bold", progetto.branch)],
      [#titolo-etichetta("Commit verificato", colore: menta) #v(5pt) #link(link-commit, text(size: 13pt, fill: white, weight: "bold", progetto.commit.slice(0, 12)))],
      align(horizon, text(size: 11pt, fill: rgb("#dbe8f4"), progetto.data)),
    ),
  ))
  #v(1pt)
]
