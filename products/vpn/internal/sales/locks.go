package sales

import "sync"

// stripes is how many orders can be worked on without waiting for each other,
// unless two share a stripe.
const stripes = 64

// orderLocks holds an order still while it is fulfilled. One process serves
// one bot, so a lock in memory is enough.
type orderLocks [stripes]sync.Mutex

func (l *orderLocks) lock(orderID int64) (unlock func()) {
	m := &l[orderID%stripes] // ids are positive
	m.Lock()
	return m.Unlock
}
