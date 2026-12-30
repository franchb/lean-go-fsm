namespace ExecutorDelivery

/-- The expiry boundary belongs to the replacement worker. -/
def available (now expires : UInt64) : Bool := decide (expires ≤ now)

/-- The caller compares workflow, operation and occurrence in sameKey. -/
def current (sameKey : Bool) (offered stored now expires : UInt64) : Bool :=
  if sameKey then if offered == stored then decide (now < expires) else false else false

/-- Never schedule parked work, even beyond the retry deadline. -/
def permitted (parked : Bool) (now due : UInt64) : Bool :=
  if parked then false else available now due

end ExecutorDelivery
