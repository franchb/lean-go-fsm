import LeanGoFsm.DSL

fsm Order where
  states [Created, Paid, Shipped, Delivered, Refunding, Cancelled]
  events [Pay, Ship, Deliver, Cancel, Refund]
  actions [Charge, Dispatch, Confirm, Refund, CloseOrder]
  initial Created
  transitions {
    Created on Pay => Paid emits [Charge],
    Created on Cancel => Cancelled emits [CloseOrder],
    Paid on Ship => Shipped emits [Dispatch],
    Paid on Cancel => Refunding emits [Refund],
    Paid on Refund => Refunding emits [Refund],
    Shipped on Deliver => Delivered emits [Confirm, CloseOrder],
    Shipped on Cancel => Refunding emits [Refund],
    Shipped on Refund => Refunding emits [Refund],
    Refunding on Cancel => Cancelled emits [CloseOrder],
    Refunding on Refund => Cancelled emits [CloseOrder]
  } default stay
