package bridge

import (
	"fmt"

	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

const latelyChars = 400

// tellLately writes down the last packets sent to a server that ended the connection for one it could not read. Plain
// inputs are counted, not written.
func (r *Remote) tellLately() {
	inputs := 0
	for i := range r.lately {
		switch pk := r.lately[(r.latelyN+i)%len(r.lately)].(type) {
		case nil:
		case *packet.PlayerAuthInput:
			if inputs++; i == len(r.lately)-1 {
				r.log.Info("sent last", "inputs_before", inputs-1, "packet", clipText(fmt.Sprintf("%+v", *pk)))
			}
		case *packet.InventoryTransaction:
			r.log.Info("sent lately", "inputs_before", inputs, "packet", clipText(fmt.Sprintf("%T %+v %+v", pk, pk, pk.TransactionData)))
		default:
			r.log.Info("sent lately", "inputs_before", inputs, "packet", clipText(fmt.Sprintf("%T %+v", pk, pk)))
		}
	}
}

func clipText(s string) string { return s[:min(len(s), latelyChars)] }
