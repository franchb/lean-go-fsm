import CheckpointModel

namespace CheckpointContract
open CheckpointModel SourceCheckpoint

/-- The extracted fold returns the last member of the longest confirmed prefix.
Whole-batch mode may use that answer only if there is no gap. -/
def maximum : Prop := ∀ saved xs,
  let f := scanAll ⟨saved, false⟩ xs
  let last := (((xs.takeWhile ready).getLast?).map (·.occ.position)).getD saved
  choose saved f false = last ∧ choose saved f true = (if xs.all ready then last else saved)

/-- Every advance after any finite history ends a contiguous prefix. Each
member has an actual confirmation event after submission, while the exact
generation, occurrence and attempt were pending. -/
def prefixEvidence : Prop := ∀ g start events whole,
  let s := run (initial g start) events
  propose s whole ≠ s.saved →
    ∃ pre last rest, batch s = pre ++ [last] ++ rest ∧
      propose s whole = last.occ.position ∧ (whole = true → rest = []) ∧
      ∀ x ∈ pre ++ [last],
        let t := Token.mk g x.occ x.attempt
        ∃ before after, events = before ++ [.receipt t .confirmed] ++ after ∧
          .submit x.occ x.attempt ∈ before ∧
          (run (initial g start) before).unknown = none ∧
          waiting t ∈ (run (initial g start) before).slots

/-- Extending a history cannot regress the saved cursor or switch generation. -/
def monotone : Prop := ∀ s events,
  s.saved ≤ (run s events).saved ∧ (run s events).generation = s.generation

/-- Only a successful write or an authoritative read of an unresolved
proposal can advance the saved cursor. -/
def authority : Prop := ∀ s e,
  let p := (step s e).saved
  s.saved ≠ p →
    (∃ whole, e = .save whole .saved ∧ p = propose s whole) ∨
    (s.unknown = some p ∧ (e = .readback p ∨ e = .restart p))

/-- A lost response preserves the old cursor and bars every further change
until an authoritative read of either possible position. -/
def uncertain : Prop := ∀ s whole,
  let p := propose s whole
  s.saved < p →
  let u := step s (.save whole .unknown)
  u.saved = s.saved ∧ u.unknown = some p ∧
  ∀ e, step u e ≠ u →
    ∃ pos, (pos = s.saved ∨ pos = p) ∧ (e = .readback pos ∨ e = .restart pos)

/-- Every unresolved target comes from an actual advance proposed before
the reply was lost. Thus the same prefix guarantee covers readback. -/
def unresolved : Prop := ∀ g start events p,
  (run (initial g start) events).unknown = some p →
    ∃ before whole after, events = before ++ [.save whole .unknown] ++ after ∧
      let s := run (initial g start) before
      p = propose s whole ∧ s.saved < p

/-- A definite failure never consumes the proposal. -/
def failedSave : Prop := ∀ s whole, step s (.save whole .failed) = s

/-- An unsolicited or foreign receipt has no effect. A timeout does not
retire a pending attempt. -/
def ignored : Prop := ∀ s t result,
  (s.generation ≠ t.generation ∨ waiting t ∉ s.slots ∨ result = .timeout) →
    step s (.receipt t result) = s

/-- Once a ticket has expired it can never fill a gap, even if a later
retry returns to the same batch. -/
def stale : Prop := ∀ s t,
  t.attempt ≤ s.highWater → waiting t ∉ s.slots → ∀ events,
  let later := run s events
  step later (.receipt t .confirmed) = later

/-- A definite failure retires this attempt. -/
def retires : Prop := ∀ s t, s.generation = t.generation → s.unknown = none →
  waiting t ∉ (step s (.receipt t .failed)).slots

/-- The first changed occurrence invalidates the whole suffix. Even rows
that match again later must start without a ticket or confirmation. -/
def changedSuffix : Prop := ∀ (pre : List Slot) (old : Slot) rest row rows,
  old.occ ≠ row →
    align (pre ++ old :: rest) (pre.map Slot.occ ++ row :: rows) =
      pre ++ (row :: rows).map (fun r => ⟨r, 0, .idle⟩)

/-- A shorter matching retry preserves every held receipt. Saving its
confirmed batch consumes exactly that prefix, leaving the tail intact. -/
def splitRetry : Prop := ∀ (s : State) (pre : List Slot) last tail,
  let part := pre ++ [last]
  s.slots = part ++ tail → s.unknown = none →
  ordered s.saved (part.map Slot.occ) → part.all ready →
  let retry := step s (.batch (part.map Slot.occ))
  retry.slots = s.slots ∧ batch retry = part ∧
    let saved := step retry (.save true .saved)
    saved.saved = last.occ.position ∧ saved.slots = tail

/-- Only the full source identity determines a command key, across attempts. -/
def stableKey : Prop := ∀ a b t u, opKey a t = opKey b u ↔
  a = b ∧ t.generation = u.generation ∧ t.occ = u.occ

/-- Any saved advance, including readback after a lost response, ends a
contiguous segment of the batch that justified it. Every member has a
matching durable decision in the supplied authoritative observations. -/
def committedPrefix : Prop := ∀ stream (expected : Occurrence → Request) g start (log : List (Event × Option Record)) e,
  let events := log.map (reconcile stream expected)
  let s := run (initial g start) events
  let p := (step s e).saved
  s.saved ≠ p →
    ∃ before pre last rest, List.IsPrefix before events ∧
      batch (run (initial g start) before) = pre ++ [last] ++ rest ∧ p = last.occ.position ∧
      ∀ x ∈ pre ++ [last], ∃ r : Record,
        (.receipt ⟨g, x.occ, x.attempt⟩ .confirmed, some r) ∈ log ∧
        r.committed = true ∧ r.key = (stream, g, x.occ) ∧ r.request = expected x.occ

/-- Once a command has been decided, no sequence of retries adds a
decision or a plan. A single retry gets the stored decision iff it matches. -/
def commandReplay : Prop := ∀ d q (retries : List Decision),
  ((submitCommand (some d) q).2.1 = some d ↔ q.request = d.request) ∧
  retries.foldl (fun acc a =>
    let out := submitCommand acc.1 a
    (out.1, acc.2 ++ out.2.2)) (some d, []) = (some d, [])

/-- Cursor positions and both counters never regress under any interleaving. -/
def durableCounters : Prop := ∀ (s : CursorRow) (xs : List Statement),
  let later := xs.foldl writeRow s
  s.epoch ≤ later.epoch ∧ s.cursor ≤ later.cursor ∧ s.issued ≤ later.issued

/-- No old owner can change a row, even after future claims or reservations. -/
def fencedUpdates : Prop := ∀ (s stale : CursorRow) (xs : List Statement) c,
  stale.epoch < s.epoch →
    let later := xs.foldl writeRow s
    writeRow later (.update stale c) = later

/-- A second successful reservation, even after failover, must return a
strictly larger attempt than the first. -/
def uniqueTickets : Prop := ∀ s a b (xs : List Statement),
  let first := writeRow s (.update a .reserve)
  let later := xs.foldl writeRow first
  let second := writeRow later (.update b .reserve)
  first ≠ s → second ≠ later → first.issued < second.issued

/-- A new owner observes an uncertain write if it committed before takeover.
If the write arrives later, it cannot change even an unchanged cursor. -/
def takeoverRead : Prop := ∀ (s : CursorRow) c, s.epoch < 2^63-1 →
  let written := writeRow s (.update s c)
  let observed := writeRow written .claim
  let fresh := writeRow s .claim
  observed.cursor = written.cursor ∧ observed.issued = written.issued ∧
  fresh.cursor = s.cursor ∧ fresh.issued = s.issued ∧
  writeRow fresh (.update s c) = fresh

end CheckpointContract
