import UploadMigration

namespace UploadMigrationProofs
open LeanGoFsm.Migration UploadMigration

private theorem data_save (s : Upload.State) (d : Upload.Data) : (save s d).data = d := by
  cases d with
  | mk p t =>
    unfold save Saved.data
    congr 1
    apply UInt64.toNat_inj.mp
    have bound := t.toNat_lt
    simp only [UInt64.toNat_ofNat', UInt32.toNat_ofNat', UInt64.toNat_toUInt32]
    omega

private def event : LegacyUpload.Event → Upload.Event
  | .Begin => .Begin | .Sent => .Sent | .Ack => .Ack | .Timeout => .Timeout
  | .Pause => .Pause | .Resume => .Resume | .Cancel => .Cancel | .Ignore => .Ignore

private theorem classify (d : LegacyUpload.Data) (i : Upload.Input) :
    event (LegacyUpload.classify d (input i)) = Upload.classify (data d) i := by
  cases i with
  | Sent t | Resume t => by_cases h : d.attempt < t <;> simp [*, LegacyUpload.classify, Upload.classify, input, data, event]
  | Ack p t =>
    by_cases hp : d.part = p <;> by_cases ht : d.attempt = t <;>
      simp [*, LegacyUpload.classify, Upload.classify, input, data, event]
  | Timeout t => by_cases h : d.attempt = t <;> simp [*, LegacyUpload.classify, Upload.classify, input, data, event]
  | _ => rfl

private theorem enabled (s : LegacyUpload.State) (e : LegacyUpload.Event) :
    LegacyUpload.enabled s e = Upload.enabled (state s) (event e) := by
  cases s <;> cases e <;> rfl

private theorem advance (s : LegacyUpload.State) (e : LegacyUpload.Event) :
    state (LegacyUpload.stepResult s e).state = (Upload.stepResult (state s) (event e)).state ∧
    (LegacyUpload.stepResult s e).actions.toList.map action =
      (Upload.stepResult (state s) (event e)).actions.toList := by
  cases s <;> cases e <;> exact ⟨rfl, rfl⟩

private theorem update (s : LegacyUpload.State) (d : LegacyUpload.Data) (i : Upload.Input)
    (e : LegacyUpload.Event) :
    data (LegacyUpload.update s d (input i) e) = Upload.update (state s) (data d) i (event e) := by
  cases h : Upload.enabled (state s) (event e) <;>
    cases i <;> simp [LegacyUpload.update, Upload.update, enabled, h, input, data]

private theorem effect_arguments (s next : LegacyUpload.State) (d after : LegacyUpload.Data)
    (i : Upload.Input) (a : LegacyUpload.Action) :
    effect (LegacyUpload.bindEffect s d (input i) next after a) =
      Upload.bindEffect (state s) (data d) i (state next) (data after) (action a) := by
  cases a <;> rfl

private theorem dispatch (o : Old) (n : Saved) (h : related o n) (i : Upload.Input) :
    related (oldStep o i).1 (newStep n i).1 ∧ (oldStep o i).2 = (newStep n i).2 := by
  obtain ⟨s, d⟩ := o
  obtain ⟨hs, hd⟩ := h
  let e := LegacyUpload.classify d (input i)
  obtain ⟨hs', ha⟩ := advance s e
  have hd' := update s d i e
  dsimp only [e] at hs' ha hd'
  have state_save (s : Upload.State) (d : Upload.Data) : (save s d).state = s := rfl
  simp only [oldStep, newStep, related, state_save, data_save, LegacyUpload.stepInput,
    Upload.stepInput, Upload.enabledInput, LegacyUpload.enabledInput, ← hs, ← hd,
    ← classify, ← enabled, ← hs', ← hd', ← ha, List.map_map, Function.comp_def, effect_arguments, and_self, eq_self]

theorem future_behavior : futureBehavior := by
  have c : Contract oldStep newStep (fun _ => True) migrate related :=
    ⟨fun s _ => ⟨rfl, (data_save _ _).symm⟩, dispatch⟩
  exact fun s inputs => c.after_restore s trivial inputs

end UploadMigrationProofs
