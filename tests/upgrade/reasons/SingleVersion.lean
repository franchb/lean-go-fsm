import Upload

namespace SingleVersion

def preservesDispatch : Prop := ∀ s d i,
  (Upload.explainInput s d i).result = Upload.stepInput s d i

theorem preserves_dispatch : preservesDispatch := by intro s d i; rfl

end SingleVersion
