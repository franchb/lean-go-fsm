import Lean

namespace LeanGoFsm.GuardedChoice

inductive Mode where | exclusive | ordered
  deriving DecidableEq

structure Row (I B : Type) where
  name : String
  guard : I → Bool
  branch : B

/-- The fallback is eligible exactly when every declared guard is false. -/
def firstMatch (rows : List (Row I B)) (fallback : Option B) (x : I) : Option B :=
  ((rows.find? (fun r => r.guard x)).map Row.branch).or fallback

/-- The nested guard tests used by extraction implement first-match lookup. -/
def select (rows : List (Row I B)) (fallback : Option B) (x : I) (onMissing : B) : B :=
  match rows with
  | [] => fallback.getD onMissing
  | r :: rs => if r.guard x then r.branch else select rs fallback x onMissing

theorem select_firstMatch (rows : List (Row I B)) (fallback : Option B) (x : I) (onMissing : B) :
    select rows fallback x onMissing = (firstMatch rows fallback x).getD onMissing := by
  induction rows with
  | nil => rfl
  | cons r rs ih =>
    cases h : r.guard x <;> simp [select, firstMatch, h, ih]

/-- At each declared input there is an eligible branch. Exclusive rows must
also be pairwise disjoint, including rows that return the same branch. -/
def ValidOn (mode : Mode) (domain : List I) (rows : List (Row I B)) (fallback : Option B) : Prop :=
  ∀ x ∈ domain,
    ((firstMatch rows fallback x).isSome = true) ∧
    (mode = .exclusive → rows.Pairwise (fun a b => ¬ (a.guard x = true ∧ b.guard x = true)))

instance {mode : Mode} {domain : List I} {rows : List (Row I B)} {fallback : Option B} :
    Decidable (ValidOn mode domain rows fallback) := by unfold ValidOn; infer_instance

/-- Return the first failing input in domain order and the names of conflicting guards. -/
def diagnostic [Repr I] (mode : Mode) (domain : List I) (rows : List (Row I B))
    (fallback : Option B) (field : String) : Option String := domain.findSome? fun x =>
  let witness := fun (kind : String) => s!"guarded choice {kind} at {field}={reprStr x}"
  match rows.filter (fun r => r.guard x) with
  | [] => if fallback.isNone then some (witness "gap") else none
  | a :: b :: _ => if mode = .exclusive then some (witness "overlap" ++ s!" ({a.name}, {b.name})") else none
  | [_] => none

open Lean Elab Command

syntax (name := guardedChoice) "guarded_choice " ident "(" ident " : " term ")" " : " term " where "
  ident &"over" term (atomic("|" ident) " if " term " => " term)* ("|" "_" " => " term)? : command

/-- Emit direct guard tests for extraction and check the selector against the named rows in Lean. -/
elab_rules : command
  | `(guarded_choice $name ($x : $ty) : $result where $mode:ident over $domain
      $[| $labels:ident if $guards => $branches]* $[| _ => $otherwise]?) => do
    let policy ← match mode.getId with
      | `exclusive => `(Mode.exclusive)
      | `ordered => `(Mode.ordered)
      | _ => throwErrorAt mode "expected exclusive or ordered"
    let rowName := mkIdentFrom name (name.getId ++ `rows)
    let fallbackName := mkIdentFrom name (name.getId ++ `fallback)
    let validity := mkIdentFrom name (name.getId ++ `valid)
    let agreement := mkIdentFrom name (name.getId ++ `first_match)
    unless (labels.map (·.getId)).toList.Nodup do throwErrorAt name "duplicate guarded choice row name"
    let fallback ← match otherwise with
      | some value => `(some $value)
      | none => `(none)
    let rows ← (labels.zip (guards.zip branches)).mapM fun (label, guard, branch) => do
      let labelText := Syntax.mkStrLit label.getId.toString
      `(Row.mk $labelText (fun ($x : $ty) => $guard) $branch)
    elabCommand (← `(def $rowName : List (Row $ty $result) := [$rows,*]))
    elabCommand (← `(def $fallbackName : Option $result := $fallback))
    let field := Syntax.mkStrLit x.getId.toString
    elabCommand (← `(theorem $validity : ValidOn $policy $domain $rowName $fallbackName := by
      run_tac
        if let some problem := diagnostic $policy $domain $rowName $fallbackName $field then
          throwError problem
      decide +kernel))
    let missing := mkIdent (← MonadQuotation.addMacroScope `_onMissing)
    let mut body : TSyntax `term := otherwise.getD (← `($missing))
    for (guard, branch) in (guards.zip branches).reverse do
      body ← `(if ($guard : Bool) then $branch else $body)
    elabCommand (← `(def $name ($x : $ty) ($missing : $result) : $result := $body))
    elabCommand (← `(theorem $agreement ($x : $ty) ($missing : $result) :
      $name $x $missing = (firstMatch $rowName $fallbackName $x).getD $missing :=
        select_firstMatch $rowName $fallbackName $x $missing))

end LeanGoFsm.GuardedChoice
