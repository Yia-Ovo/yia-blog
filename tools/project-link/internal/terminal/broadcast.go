package terminal

func (h *Hub) broadcastLocked(ev Event) {
	for ch := range h.subscribers {
		select {
		case ch <- ev:
		default:
			// 慢终端不阻塞守护进程与引擎；丢弃积压事件时仅影响该慢终端显示。
		}
	}
}
