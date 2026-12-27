import LeanGoFsm.DSL

-- A bulk revocation removes two shares in the same transaction.
fsm Revocation where
  states [Active, Pending, Revoked, Expired]
  events [Revoke, Retry, Confirm, Expire, Bulk]
  actions [Invalidate, Unshare, BeginRevocation, RequestRevocation]
  initial Active
  transitions {
    Active on Revoke => Pending emits [Invalidate, Unshare, BeginRevocation, RequestRevocation],
    Active on Bulk => Pending emits [Invalidate, Unshare, Unshare, BeginRevocation, RequestRevocation],
    Active on Expire => Expired emits [Invalidate],
    Pending on Retry => Pending emits [RequestRevocation],
    Pending on Confirm => Revoked emits [],
    Revoked on Confirm => Revoked emits []
  } default stay
