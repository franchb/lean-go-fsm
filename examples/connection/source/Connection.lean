import LeanGoFsm.DSL

fsm Connection where
  states [Idle, Connecting, Open, Closing, Closed]
  events [Connect, Ready, Close, Ack]
  actions [Dial, Open, BeginClose, Release]
  initial Idle
  transitions {
    Idle on Connect => Connecting emits [Dial],
    Idle on Close => Closed emits [Release],
    Connecting on Ready => Open emits [Open],
    Connecting on Close => Closing emits [BeginClose],
    Open on Close => Closing emits [BeginClose],
    Closing on Ack => Closed emits [Release],
    Closing on Close => Closed emits [Release]
  } default stay
