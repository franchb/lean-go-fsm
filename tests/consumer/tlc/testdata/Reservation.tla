------------------------- MODULE Reservation -------------------------
VARIABLES receipt, result, available, retried

Init == /\ receipt = ""
        /\ result = "Pending"
        /\ available = FALSE
        /\ retried = FALSE

Reserve(id) == /\ receipt = "" /\ ~available
               /\ receipt' = id
               /\ result' = "SoldOut"
               /\ UNCHANGED <<available, retried>>

Restock == /\ receipt # "" /\ ~available
           /\ available' = TRUE
           /\ UNCHANGED <<receipt, result, retried>>

Retry(id) == /\ receipt = id /\ available /\ ~retried
             /\ retried' = TRUE
             /\ UNCHANGED <<receipt, result, available>>

Next == Reserve("request-a") \/ Restock \/ Retry("request-a")
======================================================================
