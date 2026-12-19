# Questions the owner can decide without decoding the implementation

Clarify is a decision brief for the owner, not an API between agents. Its job is to make the choice understandable: the problem, why it matters, what each answer makes of it, and which answer the actor would take and why. Shortness is useful only after those are clear. Use this reference for every actor's owner-facing questions, for the chat they are asked in, and for the answer to anything the owner asks back.

The owner decides from a picture, not from a paragraph. A question that is prose full of names and numbers gets sent back; a question that shows the situation, replays it under each option and ends in a reasoned recommendation gets answered.

## The shape of one question

Every question carries these parts, in this order. Write in the language the owner writes in; the labels translate (in Polish: _Gdzie_, _Już zdecydowane_, _Dziś_, _Analogia_, _Przykład (ilustracyjny)_, _Plusy_, _Minusy_, _Rekomendacja_, _Odpowiedź_).

| #   | Part                  | What it holds                                                                                                                                                                              | Size                 |
| --- | --------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | -------------------- |
| 1   | Title                 | The decision as a question the owner could answer in a word. A question asked again says so: _(Q70 again)_.                                                                                | one line             |
| 2   | Where                 | The project area, whether this is product behavior, development tooling, or work organization, and **how it plugs into the existing business/user flow** (1–2 sentences: what runs before it, what triggers it, what follows). | one to three lines   |
| 3   | Already decided       | The owner's own earlier answers this question rests on, by number and date, and what this question does not reopen. For a question asked again: what was chosen and why it was not enough. | one to three lines   |
| 4   | Today                 | What happens now and what it costs whom.                                                                                                                                                   | two or three lines   |
| 5   | Analogy               | The mechanism as an everyday situation, and where the comparison stops holding.                                                                                                            | one or two sentences |
| 6   | Example               | One small concrete situation in this product, with small numbers. Labelled illustrative unless observed.                                                                                   | up to three lines    |
| 7   | Picture               | ASCII of that example as it is today, with the open point marked.                                                                                                                          | up to twelve lines   |
| 8   | What each option does | The same example replayed under each option, one small picture each, ending in the outcome.                                                                                                | a few lines each     |
| 9   | Options               | Two to four, lettered, the recommended first and marked. Each with a _Plus_ line and a _Minus_ line.                                                                                       | three lines each     |
| 10  | Recommendation        | The letter, the reason, what would change it, and what it costs to change your mind later.                                                                                                 | two to four lines    |
| 11  | Answer                | `**Answer:** —`                                                                                                                                                                            | one line             |

Parts 1, 4, 6 to 11 are in every question. Part 2 can be shared by a round that is all in one area. Part 3 is dropped only when no earlier answer bears on the question. Part 5 is dropped only when no honest analogy exists (see below), never because the question "seems clear". A whole question should fit one terminal screen; if it does not, it is two decisions or the example is too big.

An MVP cuts features and edge cases, not the integrity of what is stored or published. A fault in a stored record's field, a content address, or what a reader may fetch is recommended for fixing now, with deferral as the other option. AW-49's owner overruled four recommendations to defer exactly that (D3 „Zunifikuj wszędzie teraz”, Q2 B, Q5 B, Q6 C). They took deferral where the fault lay in other contexts (Q3 A) or past the fs store (Q8).

## The ways to carry the explanation

Pick by what the owner has to see. More than one usually applies.

| Way                     | Use it to show                                           | Rule                                                                                         |
| ----------------------- | -------------------------------------------------------- | -------------------------------------------------------------------------------------------- |
| Timeline                | who does what when, and the moment the question is about | one line per event, real clock times, the open point marked `← ?`                            |
| Boxes and arrows        | who talks to whom, where a thing is stored or copied     | the product's own names in the boxes; an arrow says what travels                             |
| What the operator sees  | a log line, a screen, a CLI output, a row in a table     | the literal text, cut to the fields that matter                                              |
| Before / after          | one change with one visible effect                       | the same frame twice, only the changed part differs                                          |
| Replay per option       | how the options differ                                   | the same scenario and the same names under every option, so the difference is visible by eye |
| Grid                    | three or more cases against the options                  | rows are cases in the owner's words, cells are outcomes, not ticks                           |
| Analogy                 | a mechanism the owner has no picture of yet              | maps part for part; says where it breaks                                                     |
| Worked numbers          | a rule, a threshold, a rate                              | small enough to check in the head; run, not guessed                                          |
| Nearest confusion       | a thing easily mistaken for its neighbour                | one line: _this is not <X>; <X> is …_                                                        |
| What is the same in all | options that share most of their behavior                | say the common part once, before the options                                                 |
| If nothing is decided   | the cost of leaving it                                   | what ships by default and when that default stops being free                                 |
| Strongest case against  | a recommendation the owner might wave through            | the best honest reason for the option not recommended, in its own line                       |
| What this answer opens  | a choice that forces a later one                         | _A makes Q9 unnecessary; B means deciding <…> next_                                          |

### Pictures

- A fenced `text` block, at most 72 columns and about twelve lines, so it survives a dialog preview, a narrow terminal and the note.
- Real names from the product and from the example (`trace_id`, `alias=acme`), never `foo`, `X`, `service A`.
- Mark the open point (`← ?`) in today's picture and the outcome (`→ …`) in each option's picture.
- The same scenario in every picture of one question. A new scenario per option hides the difference the owner is choosing between.
- A legend line when a symbol is not obvious. No decoration: a box that carries no name and an arrow that carries no meaning are removed.
- Values that were not observed are labelled illustrative once, on the example, not on every line.

### Analogies

An analogy earns its place when it lets the owner predict what each option does before reading the options. Test it: name each part of the analogy and the real part it stands for; if one side has a part with no partner, the analogy teaches something false. Say in a clause where it stops holding. One analogy per question, carried through the options when it can be (_A puts both papers in separate folders; B leaves them in one_). No honest analogy: leave the part out, and let the example and the picture carry it. An analogy never replaces the example in the product.

### Options, pluses and minuses

- Two to four real alternatives. Keeping the current approach is an option whenever it is defensible; for a question asked again, keeping the earlier answer is always one.
- A _Plus_ is what the owner gets: time not spent checking, a mistake that cannot happen, a later choice kept open. A _Minus_ is what the owner pays or keeps living with: work, waiting, a risk that stays, a thing to keep in sync. Neither is a property of the technology ("simpler", "more flexible") without the consequence it has here.
- Every option has both lines. An option with no minus has not been looked at; an option with no plus is not an option.
- Costs all options share are said once, before the options, not hidden.
- No invented estimates, savings or guarantees. A cost that rests on a rule or figure nobody ran is run once before the owner sees it.

### The recommendation

It is its own closing paragraph, not a tag on option A.

1. **The letter**, and how firmly: _A_, or _A, narrowly_ when it is close. No recommendation is allowed only for a pure preference, and then the paragraph says so and why.
2. **The reason in the owner's terms**: what it keeps of what they already decided or asked for, and what it removes. Cite the finding in Work it rests on.
3. **What would change it**: the one condition under which the actor would recommend another letter. This is what the owner checks against what only they know. When the records can answer that condition, measure it before the question is sent and write the number here; leave to the owner only what they alone know. INK-17's AQ2 said "C, if agents often change files by command" while the hub's log already held a finished Claude mission with 187 `Bash` calls and 0 recognised writes.
4. **The way back**: what it costs to change this answer later — a line switched, a migration, a name other code depends on.

When the previous round was taken whole as recommended, the highest-stakes question also carries the strongest honest case for the option not recommended.

## Answers in context

- **The owner's earlier answers are quoted, not assumed remembered.** _In Q70 you chose B: every lookup logs the provider and the alias. That was not enough, because …_ By number and date, in their words where the note has them.
- **A question asked again is marked as one**, says what was learned since, and offers the earlier answer as an option with its real cost now.
- **A question that depends on another in the round names the answer it assumes** (_assuming Q7 A; if you take Q7 B this question falls away_).
- **The round opens with a map**: one line per question with its number, the decision and the recommended letter, the highest stakes first, so the owner sees the size of the round before reading it. It closes with the same map as a recap; the recap never replaces the questions.
- **The reply is cheap.** Where the harness has a question dialog, use it. Otherwise end the round with the form of the reply: _Answer as `7A 8B`, or in words; `7?` asks me to explain Q7 again._
- **A question back is answered inside the same frame**: the same example, the same picture redrawn with the part they asked about, the same letters. The answer stays open; nothing the owner said while asking is recorded as a choice. If their question shows the brief was missing something, the question in the note is rewritten before it is asked again.
- **An answer is echoed once**, in a line: what it authorizes and what follows from it (_7A: a stage is refused on stale results → I add the check to task 3_). Then it is written in the note in the owner's words, dated.

### In a question dialog

A dialog can hide the chat, so nothing in it may depend on text printed above it.

- Print the full briefs in chat first, then open the dialog, four questions to a call.
- The dialog's question text is short: the area, the decision, and one line of the strongest case against the recommended option.
- Each option's description says what the owner gets and what it costs. Each option's preview is the whole picture again: the scenario, what this option makes of it, and one `+` / `−` line. A preview that says "see above" is empty.

## Build the explanation

1. Start with the reader's decision and the affected person or activity. Do not assume the owner remembers the conversation or knows the flow's vocabulary.
2. Describe today's problem and its consequence. Ask why until the relevant cause is clear; use a Five Whys investigation when useful, not five compulsory paragraphs in every question. Mark an inferred cause as a hypothesis.
3. Show one small situation before naming the mechanism. Prefer a running example from this product. Label an invented scenario as illustrative; do not present an example as a measured failure or a real test result.
4. Draw that situation, then draw it again under each option. Explain what changes after the choice and what stays unchanged. Include who acts, when, and rollout only when they affect the decision.
5. Give each option its plus and its minus, then recommend. Give the best honest reason to keep the current approach.

One question is one decision. For several related decisions, explain shared context once and reuse the same example and the same picture. A comparison table is a recap, not the only explanation.

## Locate the decision before comparing options

Name the affected project area, the job the proposed component does, and where it plugs into the existing business/user flow of the product (what happens right before it and what consumes its output). Say whether this is product behavior (for example, folding agent events into traces), a tool used to develop that product (checking an agent's plan and test results), or a way of organizing the implementers. Do not make the owner infer that boundary from a language name, a file path, or words such as "engine", "pipeline" and "process". If a term is needed, name the concrete thing it means before using the label.

Explain who calls the component, when, what it reads, what operation it performs and what it returns or refuses. Where two options provide the same behavior, state that common mechanism first; then explain what actually differs. "Rust" and "TypeScript" do not explain what either program controls. A location/domain anchor provides context, not a request for the owner to approve filenames. Explain a distinguishing operation rather than paraphrasing its label: for example, selecting file versions for Git's preparation area is different from saving files and from creating a commit. State the breadth of checked inputs when it exceeds the motivating example, and disclose shared costs as well as option-specific ones; documentation-triggered reruns must not be hidden behind an example about code alone.

Include the material development consequence of each option: how rules or requirements can change, what must be updated with them, and what can go wrong if those parts drift. Label possible future difficulties as risks, not measured failures or invented forecasts. Keep this proportional to the decision; do not turn every question into a full architecture lesson.

## Write for a decision, not for familiarity with the tools

- Use ordinary language and full sentences. Name the person, thing and action. Explain an essential term at first use; remove an internal label if the owner does not need it. Put paths, schemas and command details in Work or technical notes, not in place of a reason to choose.
- A business explanation describes consequences for the owner's work: time spent checking, mistaken approvals, waiting, cost, confidence and maintenance. It does not replace jargon with equally vague management language.
- A product plan starts from the intended result and how to check it. A file list is optional implementation coordination; it does not define the product's scope, prove the feature works or belong to the owner's decisions by default.
- Do not ask the owner to choose an internal representation when the existing constraints settle it. Explain a technical choice only if it changes scope, cost, risk or an expensive-to-reverse commitment the owner must decide.
- Before accepting a rewrite, compare it with the actual proposed behavior: what is checked, when, against which input, and which failure it catches. The example, the pictures and the options must describe that same behavior. Checking a plan before execution is not monitoring edits during execution. If the rewrite adds a capability, treat it as a scope proposal, not a wording improvement.
- Keep caveats beside the claim. Checking that tests ran does not prove they are sufficient; a reviewer verdict does not become an owner approval.
- In a standalone note or printed page, retain the motivating explanation. Do not apply slide-style brevity by hiding essential context in another artifact.

## Existing grammar, richer context

Keep the current `## Clarify`, `### Q<n>.`, ordered letter options, `**Answer:** —` and decision/log grammar. The parts above go between the heading and the options, the recommendation between the options and the answer line. Keep one answer line per question. Do not rename or silently reinterpret a question the owner has already answered. A rewrite before an answer may change a recommendation, but must record that change.

````markdown
### Q7. Should an agent have to rerun the checks after it changes the code?

**Where:** development tooling — how a stage gets reported ready. Not product behavior.
**Already decided:** Q3 B (2026-11-02): the agent reports a stage ready, not the reviewer. This question does not reopen that.

**Today:** an agent can report a stage ready on an earlier green run. If the code changed after that run, the report does not say whether the current code was ever checked, and the reviewer has to compare times by hand.

**Analogy:** a car passes its inspection on Monday and gets new brakes on Tuesday. The sticker is genuine, but it describes Monday's car. (It stops holding at the pace: an inspection is yearly, an edit here is minutes after the run.)

**Example (illustrative):** the span-projection tests pass, then the agent changes how redelivered events are folded, then it reports the stage ready.

```text
10:02  tests run             ✔ green    ← the report cites this run
10:09  agent edits the fold             (redelivered events folded anew)
10:11  "stage ready"                    ← ? which code is the green about
```

**What each option makes of it:**

```text
A  require current results
   10:11  "stage ready"  refused: results older than the last edit
   10:12  tests run      ✔ green
   10:13  "stage ready"  accepted   → green is about the code handed over

B  keep today's process
   10:11  "stage ready"  accepted   → green is about 10:02's code
          caught only if the reviewer compares the times
```

- A. **Require current results** (recommended).
  - Plus: a report always describes the code that is handed over; nobody compares times by hand.
  - Minus: every late edit costs one more run, and there is one check to keep working. It still does not show the tests cover the change.
- B. **Keep today's process.**
  - Plus: nothing to build or maintain.
  - Minus: a stale green passes whenever the hand check is skipped.

**Recommendation: A.** It keeps your Q3 choice (the agent reports) and closes the one case where that report can be wrong without anyone lying (Work, _Stale results_). I would say B if every stage were rerun by a person anyway. The way back is cheap: the check is one rule, switched off in one place.

**Answer:** —
````

This is an illustrative decision brief, not a report that a particular projection bug occurred. The task's Work holds its actual evidence and source citations.

## Review before asking

Can a reader, using this question and its shared introduction, explain:

- Which project area is this about: product behavior, development tooling, or organization of the work?
- What problem are we solving, and why now?
- Who checks or changes what, when, against which input, and with what result?
- What would change in one concrete situation, and can they point at it in the picture?
- What does each answer authorize, cost and leave out?
- Why this recommendation, and what would have to be true for another answer to be better?
- Why might someone reasonably choose the alternative?
- As the project evolves, what needs to stay in sync and what failure could that drift cause?

And of the brief itself:

- Does every picture use the same scenario and the product's own names, and fit 72 columns?
- Does the analogy map part for part, and say where it breaks?
- Has every option a plus and a minus stated as a consequence here, not as a property of a technology?
- Are the owner's earlier answers quoted where the question rests on them?
- Does the dialog, where one is used, stand without the chat above it?

If not, repair the missing explanation instead of appending a glossary or more acronyms. Review the explanation, not just heading and option counts. Automated structure checks and an agent critique cannot establish that the owner understood. If the owner says it is unclear, rewrite before asking for an answer, keep the answer open, and record the feedback without treating it as approval.

## YAML decision packs for voice and e-ink readers

When a round has several decisions (or a whole-proposal round) and the owner wants to review them on an e-ink reader (Boox / Supernote) or answer by **voice**, export the round as one structured **YAML Decision Pack** matching `contracts/decision-pack.schema.json` (example: `contracts/examples/decision-pack/sample.yaml`).

- **One source of truth:** every decision carries its `id` (`Q<n>`), `where`, `already_decided`, `analogy`, `example` (with `replay`), lettered `options` (`plus` / `minus`), `recommendation` (`key`, `summary`, `reason`, `when_to_change`, `way_back`), `voice` (`prompt`, `accept_utterance`, `change_utterance`), and `answer: null`.
- **E-ink booklet:** render straight from YAML with `just decision-pack <file.yaml> [out.pdf] [a4|boox-tab-x-c|supernote-manta]`. The PDF uses the `DESIGN.md` ("Leśny zielnik") theme with a wide lined `MOJE UWAGI` right-hand margin on every page, `MOJA DECYZJA` checkboxes, and a final lined summary page.
- **Voice replies:** read `voice.prompt` aloud or let the owner dictate by `Q<n>` using `reply_templates` (`accept_all`, `accept_with_changes`, `voice_hint`), then record their words into each decision's `answer: { choice, mode: voice|eink|text, words, date }` and back into `## Clarify` / `## Decisions`.
