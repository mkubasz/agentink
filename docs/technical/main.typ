#import "lib.typ": *
#show: setup

#let part(title, sub) = {
  pagebreak(weak: true)
  v(1fr)
  align(center)[
    #text(11pt, fill: accent, tracking: 2pt, upper(sub)) \ #v(4pt)
    #text(26pt, weight: "bold", fill: ink, title)
  ]
  v(1fr)
  counter(heading).update(0)
}

// Cover
#page(footer: none)[
  #v(3cm)
  #align(center)[
    #text(11pt, fill: accent, tracking: 2pt)[AGENTINK] \ #v(8pt)
    #text(28pt, weight: "bold", fill: ink)[Globalna dokumentacja techniczna] \ #v(4pt)
    #text(22pt, weight: "bold", fill: ink)[Global Technical Documentation] \ #v(14pt)
    #line(length: 40%, stroke: 0.8pt + accent) #v(10pt)
    #text(11pt)[Stan na / As of 22 December 2026 · branch `develop` · commit `0d31b22` + uncommitted INK-24, INK-25, ADR 0034] \ #v(6pt)
    #text(10pt, fill: luma(90))[Część I: polski · Part II: English]
  ]
  #v(1fr)
  #note([Zakres / Scope], [Jeden dokument, dwie wersje językowe o tej samej strukturze. Źródło: archiwum `docs/research/archive/` sprawdzone z bieżącym repozytorium. \ One document, two language versions with the same structure. Source: the `docs/research/archive/` notes checked against the current repository.])
]

#outline(title: [Spis treści / Contents], depth: 2, indent: 1em)

#part([Część I: Polski], [Dokumentacja techniczna])
#include "pl.typ"

#part([Part II: English], [Technical documentation])
#include "en.typ"
