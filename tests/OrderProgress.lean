import OrderTemporalProofs

-- The production model must satisfy the universal bound. The separate
-- startup fixture deliberately adds a self-loop and checks its own model.
example : ∀ s, OrderTemporal.Until OrderTemporal.next OrderTemporal.safe
    OrderContract.terminal 4 s :=
  OrderTemporal.Proofs.order_four.mpr (by decide +kernel)
