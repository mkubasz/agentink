// Multi-page decision booklet rendered directly from a YAML Decision Pack
// (contracts/decision-pack.schema.json), styled in DESIGN.md ("Leśny zielnik")
// with a wide lined right-hand margin ("MOJE UWAGI") for e-ink stylus notes
// and ready-to-speak voice reply templates.
#import "lib.typ": *

#let pack = if "pack" in sys.inputs {
  yaml(bytes(sys.inputs.pack))
} else if "pack_path" in sys.inputs {
  yaml(sys.inputs.pack_path)
} else {
  panic("decision-pack.typ requires --input pack=<yaml> or --input pack_path=<path>")
}

#let page-w = float(sys.inputs.at("page_w", default: "210")) * 1mm
#let page-h = float(sys.inputs.at("page_h", default: "297")) * 1mm
#let margin-notes-w = if page-w >= 190mm { 30mm } else { 22mm }
#let content-right = margin-notes-w + 13mm
#let page-left = 14mm
#let page-top = 18mm
#let page-bottom = 16mm

#let project-label = upper(pack.at("project", default: "AGENTINK"))
#let header-right = pack.at("spec_id", default: "") + " / " + pack.at("round", default: "")
#let footer-left = if pack.at("status", default: "proposal") == "final" {
  "ZATWIERDZONE · REJESTR DECYZJI"
} else {
  "PROPOZYCJA · DO KOMENTARZY"
}

// Right-hand lined notes column drawn on every page's background.
#let notes-margin() = place(
  top + right,
  dx: -9mm,
  dy: page-top - 2mm,
  block(
    width: margin-notes-w,
    height: page-h - page-top - page-bottom + 2mm,
    inset: (left: 4mm, top: 0mm),
    stroke: (left: 0.6pt + theme.border),
    {
      align(left, text(font: body-font, size: 7pt, weight: 700, tracking: 0.08em, fill: theme.muted-fg)[MOJE UWAGI])
      v(4mm)
      let lines-count = calc.max(1, calc.floor(((page-h - page-top - page-bottom - 10mm) / 11mm)))
      stack(spacing: 11mm, ..range(lines-count).map(_ => line(length: 100%, stroke: 0.45pt + theme.border)))
    },
  ),
)

#let checkbox(size: 3.6mm, stroke-color: theme.input) = box(
  width: size,
  height: size,
  fill: white,
  stroke: 0.85pt + stroke-color,
  radius: 1pt,
  baseline: 18%,
)

#set page(
  width: page-w,
  height: page-h,
  fill: white,
  margin: (left: page-left, right: content-right, top: page-top, bottom: page-bottom),
  background: notes-margin(),
  header: {
    set text(font: body-font, size: 7.5pt, weight: 600, tracking: 0.06em, fill: theme.muted-fg)
    grid(
      columns: (1fr, auto),
      project-label,
      header-right,
    )
    v(1.2mm)
    line(length: 100%, stroke: 0.5pt + theme.border)
  },
  footer: {
    line(length: 100%, stroke: 0.5pt + theme.border)
    v(1.2mm)
    set text(font: body-font, size: 7.5pt, weight: 400, tracking: 0.04em, fill: theme.muted-fg)
    context grid(
      columns: (1fr, auto),
      footer-left,
      [#counter(page).display() / #counter(page).final().first()],
    )
  },
)

#set text(font: body-font, weight: 400, size: 9.2pt, fill: theme.foreground, lang: "pl", number-type: "lining")
#set par(leading: 0.48em, spacing: 0.48em)
#show heading.where(level: 1): it => {
  set text(font: heading-font, size: 15.5pt, weight: 700, fill: theme.foreground)
  block(above: 0pt, below: 2mm, it)
}
#show heading.where(level: 2): it => {
  set text(font: heading-font, size: 12.5pt, weight: 700, fill: theme.foreground)
  block(above: 0pt, below: 1.8mm, it)
}

// ============================================================================
// Page 1 — Cover
// ============================================================================
#v(8mm)
#if "tagline" in pack {
  grid(
    columns: (5.5mm, 1fr), column-gutter: 2mm, align: (left + horizon, left + horizon),
    sprig(size: 5mm),
    text(font: body-font, size: 8pt, weight: 700, tracking: 0.1em, fill: theme.primary, pack.tagline),
  )
  v(10mm)
}

#par(leading: 0.35em)[#text(font: heading-font, size: 30pt, weight: 700, fill: theme.foreground, pack.title)]
#v(6mm)

#if "subtitle" in pack {
  text(font: body-font, size: 13pt, weight: 400, fill: theme.primary, pack.subtitle)
  v(2mm)
}
#text(font: body-font, size: 9.5pt, fill: theme.muted-fg)[#pack.round · wersja YAML → e-ink / voice · do ręcznych komentarzy]

#if "status_banner" in pack {
  v(8mm)
  box(
    width: 100%,
    fill: theme.background,
    stroke: 0.8pt + theme.border,
    radius: 4pt,
    inset: 4mm,
    {
      text(font: body-font, size: 9.8pt, weight: 700, fill: theme.foreground, pack.status_banner.heading)
      v(1.5mm)
      text(font: body-font, size: 9.3pt, fill: theme.foreground, pack.status_banner.body)
    },
  )
}

#v(8mm)
#dotted-rule(color: theme.border)
#v(3mm)
#text(font: body-font, size: 8.5pt, fill: theme.muted-fg)[
  #(calc.round(page-w.mm()))×#(calc.round(page-h.mm())) mm · szeroki margines na uwagi · pola decyzji · gotowe odpowiedzi głosowe
]
#if "source" in pack {
  v(1.5mm)
  text(font: mono, size: 8pt, fill: theme.muted-fg)[Źródło: #pack.source]
}

// ============================================================================
// Page 2 — Document map (Table of Contents)
// ============================================================================
#pagebreak()
#heading(level: 1, outlined: false)[Mapa dokumentu]
#outline(title: none, indent: 1.2em, depth: 2)
#v(6mm)
#dotted-rule(color: theme.border)
#v(3mm)
#text(font: body-font, size: 8.8pt, fill: theme.muted-fg)[
  Wpisuj uwagi na prawym marginesie. Przy otwartych decyzjach zaznacz rekomendację albo wariant (A/B/…) i wpisz zmianę — albo podyktuj odpowiedź głosem według strony „Gotowa odpowiedź”.
]

// ============================================================================
// Page 3 — How to read + Settled foundation
// ============================================================================
#let has-intro = ("how_to_read" in pack) or ("foundation" in pack)
#if has-intro {
  pagebreak()
  if "how_to_read" in pack {
    [= Jak przejść przez dokument]
    for (i, step) in pack.how_to_read.steps.enumerate() {
      [#(i + 1). #step\ ]
    }
    if "note" in pack.how_to_read {
      v(2.5mm)
      box(
        width: 100%,
        fill: theme.card-rim,
        stroke: 0.7pt + theme.border,
        radius: 3pt,
        inset: 3mm,
        text(size: 9.2pt, weight: 600, fill: theme.foreground, pack.how_to_read.note),
      )
    }
    v(6mm)
  }
  if "foundation" in pack and pack.foundation.len() > 0 {
    [= Fundament, którego już nie pytamy ponownie]
    for item in pack.foundation {
      [- #item]
    }
  }
  if "abbreviations" in pack {
    v(4mm)
    text(size: 8.8pt, fill: theme.muted-fg)[*Skróty:* #pack.abbreviations]
  }
}

// ============================================================================
// Decision sections — one decision per page for clean e-ink review
// ============================================================================
#for sec in pack.sections {
  for (didx, d) in sec.decisions.enumerate() {
    pagebreak()
    let kind = d.at("kind", default: "open")

    if didx == 0 {
      heading(level: 1)[#sec.title]
      if "intro" in sec and sec.intro != "" {
        text(size: 9.2pt, fill: if kind == "money_privacy" { theme.destructive } else { theme.muted-fg }, weight: if kind == "money_privacy" { 700 } else { 400 }, sec.intro)
        v(2.5mm)
      }
    }

    heading(level: 2)[#d.id — #d.title]

    if "recommendation" in d {
      let rec = d.recommendation
      let rec-label = if kind == "settled" {
        "Już wybrane:"
      } else if kind == "conditional" {
        "Warunkowe:"
      } else if kind == "money_privacy" {
        "Propozycja (koszt / prywatność):"
      } else {
        "Rekomendacja:"
      }
      text(weight: 700, fill: theme.foreground)[#rec-label ]
      if "key" in rec {
        pill(rec.key)
        h(1.5mm)
      }
      text(weight: 600, fill: theme.foreground, rec.summary)
      v(1.5mm)
    }

    if "where" in d and d.where != "" {
      [*Gdzie:* #d.where\ ]
    }
    if "already_decided" in d and d.already_decided != "" {
      [*Już zdecydowane:* #d.already_decided\ ]
    }
    if "depends_on" in d and d.depends_on != "" {
      [*Zależy od:* #d.depends_on\ ]
    }
    if "today" in d and d.today != "" {
      [*Dziś:* #d.today\ ]
    }
    if "analogy" in d and d.analogy != "" {
      [*Analogia:* #d.analogy\ ]
    }

    if "example" in d {
      let ex = d.example
      let ex-title = if ex.at("illustrative", default: true) { "Ten sam przykład (ilustracyjny):" } else { "Ten sam przykład:" }
      [*#ex-title* #ex.setup]
      if "replay" in ex and ex.replay != "" {
        v(1mm)
        box(
          width: 100%,
          fill: theme.background,
          stroke: 0.7pt + theme.border,
          radius: 3.5pt,
          inset: (x: 2.8mm, y: 1.8mm),
          text(font: mono, size: 7.8pt, fill: theme.foreground, raw(ex.replay.trim())),
        )
      }
      v(1.5mm)
    }

    // Options table — flat "Leśny zielnik" styling
    table(
      columns: (28%, 36%, 36%),
      inset: (x: 2.2mm, y: 1.7mm),
      stroke: (x: none, y: 0.5pt + theme.border),
      fill: (_, row) => if row == 0 {
        theme.card
      } else if row > 0 and d.options.at(row - 1).at("recommended", default: false) {
        theme.card-rim
      } else {
        white
      },
      table.header(
        text(font: heading-font, size: 8.6pt, weight: 700, fill: theme.foreground)[Opcja],
        text(font: heading-font, size: 8.6pt, weight: 700, fill: theme.foreground)[Korzyść (Plus)],
        text(font: heading-font, size: 8.6pt, weight: 700, fill: theme.foreground)[Koszt (Minus)],
      ),
      ..d.options.map(opt => {
        let rec = opt.at("recommended", default: false)
        (
          {
            text(font: heading-font, size: 9.2pt, weight: 700, fill: if rec { theme.primary } else { theme.foreground })[#opt.key — ]
            text(size: 8.8pt, weight: 700, fill: theme.foreground, opt.label)
            if rec {
              linebreak()
              v(0.5mm)
              pill("rekomendowane")
            }
          },
          text(size: 8.4pt, fill: theme.foreground, opt.plus),
          text(size: 8.4pt, fill: theme.foreground, opt.minus),
        )
      }).flatten(),
    )

    if "recommendation" in d {
      let rec = d.recommendation
      v(1.8mm)
      if "reason" in rec and rec.reason != "" {
        [*Uzasadnienie:* #rec.reason\ ]
      }
      if "when_to_change" in rec and rec.when_to_change != "" {
        [*Kiedy zmienić rekomendację:* #rec.when_to_change\ ]
      }
      if "way_back" in rec and rec.way_back != "" {
        [*Droga powrotu:* #rec.way_back\ ]
      }
    }

    if "caveats" in d and d.caveats.len() > 0 {
      for c in d.caveats {
        text(size: 8.4pt, fill: theme.muted-fg)[• #c\ ]
      }
    }

    if "voice" in d {
      v(1.5mm)
      box(
        width: 100%,
        fill: theme.agent-soft,
        stroke: 0.6pt + theme.agent.transparentize(55%),
        radius: 3pt,
        inset: (x: 2.5mm, y: 1.4mm),
        text(size: 8pt, fill: theme.foreground)[
          #text(weight: 700, fill: theme.agent)[Głosem: ]
          #d.voice.prompt
          #if "accept_utterance" in d.voice [ · *„#d.voice.accept_utterance”*]
        ],
      )
    }

    // Decision bar + full-width bottom handwriting area filling the rest of the page
    if kind != "settled" {
      v(2.5mm)
      dotted-rule(color: theme.input)
      v(1.8mm)
      text(size: 8.5pt, weight: 700, tracking: 0.05em, fill: theme.muted-fg)[MOJA DECYZJA]
      h(4mm)
      checkbox(stroke-color: theme.primary)
      h(1.5mm)
      text(size: 9pt, weight: 600)[Akceptuję]
      h(4mm)
      checkbox()
      h(1.5mm)
      text(size: 9pt)[Chcę zmiany:]
      for opt in d.options {
        h(3.5mm)
        checkbox()
        h(1.2mm)
        text(font: heading-font, size: 9.2pt, weight: 700)[#opt.key]
      }
      v(2.5mm)
      context {
        let y = here().position().y
        let avail-h = page-h - page-bottom - y - 2mm
        let box-h = calc.max(36mm, avail-h)
        let inner-h = box-h - 11mm
        let line-step = 10mm
        let n = calc.max(2, calc.floor(inner-h / line-step))
        block(
          width: 100%,
          height: box-h,
          fill: white,
          stroke: 0.8pt + theme.input,
          radius: 3.5pt,
          inset: (x: 3.5mm, top: 2.5mm, bottom: 2.5mm),
          {
            text(font: body-font, size: 7.5pt, weight: 700, tracking: 0.06em, fill: theme.muted-fg)[MOJA ODPOWIEDŹ / NOTATKI ODRĘCZNE]
            v(6mm)
            stack(spacing: line-step, ..range(n).map(_ => line(length: 100%, stroke: 0.45pt + theme.border)))
          },
        )
      }
    }
  }
}

// ============================================================================
// Out of scope
// ============================================================================
#if "out_of_scope" in pack {
  pagebreak()
  [= Co jest poza obecnym zakresem]
  if "future" in pack.out_of_scope and pack.out_of_scope.future.len() > 0 {
    [*Przyszłe:*]
    for item in pack.out_of_scope.future {
      [- #item]
    }
  }
  if "in_scope_note" in pack.out_of_scope {
    v(3mm)
    [*W obecnym zakresie:* #pack.out_of_scope.in_scope_note]
  }
}

// ============================================================================
// Ready reply (voice & text) + Next steps + Related docs
// ============================================================================
#pagebreak()
= Gotowa odpowiedź

#if "reply_templates" in pack {
  let rt = pack.reply_templates
  if "accept_all" in rt {
    [== Akceptacja bez zmian]
    box(
      width: 100%,
      fill: theme.background,
      stroke: 0.7pt + theme.border,
      radius: 3.5pt,
      inset: 3mm,
      text(font: mono, size: 8.5pt, rt.accept_all.trim()),
    )
    v(3mm)
  }
  if "accept_with_changes" in rt {
    [== Akceptacja ze zmianami]
    box(
      width: 100%,
      fill: theme.background,
      stroke: 0.7pt + theme.border,
      radius: 3.5pt,
      inset: 3mm,
      text(font: mono, size: 8.5pt, raw(rt.accept_with_changes.trim())),
    )
    v(3mm)
  }
  if "voice_hint" in rt {
    [== Odpowiedź głosem]
    box(
      width: 100%,
      fill: theme.agent-soft,
      stroke: 0.7pt + theme.agent.transparentize(50%),
      radius: 3.5pt,
      inset: 3mm,
      text(size: 9.2pt, rt.voice_hint),
    )
    v(3mm)
  }
  if "note" in rt {
    text(size: 8.8pt, fill: theme.muted-fg, rt.note)
    v(3mm)
  }
}

#if "next_steps" in pack and pack.next_steps.len() > 0 {
  [= Co dalej]
  for (i, s) in pack.next_steps.enumerate() {
    [#(i + 1). #s\ ]
  }
  v(4mm)
}

#if "related_docs" in pack and pack.related_docs.len() > 0 {
  [= Powiązane dokumenty]
  for doc in pack.related_docs {
    [- #raw(doc)]
  }
}

// ============================================================================
// Final page — Full-page handwritten summary & changes sheet
// ============================================================================
#pagebreak()
= Moje podsumowanie i zmiany
#text(size: 9pt, fill: theme.muted-fg)[Wpisz numer Q, proponowaną zmianę i powód (lub podyktuj głosem wg poprzedniej strony).]
#v(4mm)
#let summary-lines = calc.max(10, calc.floor(((page-h - page-top - page-bottom - 26mm) / 11mm)))
#stack(spacing: 11mm, ..range(summary-lines).map(_ => line(length: 100%, stroke: 0.5pt + theme.border)))
