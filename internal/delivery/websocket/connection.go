package websocket

import (
	"cinerdle-back/internal/usecases/game"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gofrs/uuid"
	"github.com/gorilla/websocket"
)

const (
	outboxSize   = 64
	writeTimeout = 10 * time.Second
	pingInterval = 10 * time.Second
	pongTimeout  = 25 * time.Second
	closeTimeout = time.Second // сколько ждём ответа клиента на закрытие

	closeCodeReplaced  = 4001
	closeCodeSignedOut = 4002
)

// outgoing это событие, проверка связи или просьба закрыть соединение.
type outgoing struct {
	event     game.Event
	probe     bool
	closeCode int
}

// connection реализует game.Conn. Пишет в сокет только горутина writeLoop.
type connection struct {
	ws     *websocket.Conn
	outbox chan outgoing
	done   chan struct{} // закрывается, когда чтение закончилось
	ended  atomic.Bool   // сессия отозвана: команды больше не принимаются

	mu     sync.Mutex
	probes []chan struct{} // ждут любого сообщения от клиента
}

func newConnection(ws *websocket.Conn) *connection {
	return &connection{ws: ws, outbox: make(chan outgoing, outboxSize), done: make(chan struct{})}
}

func (c *connection) Send(event game.Event) { c.enqueue(outgoing{event: event}) }

func (c *connection) Close(reason game.CloseReason) {
	code := websocket.CloseGoingAway
	if reason == game.CloseReplaced {
		code = closeCodeReplaced
	}
	c.enqueue(outgoing{closeCode: code})
}

// Probe отправляет ping. Ответом считается любое сообщение клиента: браузер
// вправе ответить только на последний из нескольких ping.
func (c *connection) Probe() <-chan struct{} {
	answer := make(chan struct{})
	c.mu.Lock()
	c.probes = append(c.probes, answer)
	c.mu.Unlock()
	c.enqueue(outgoing{probe: true})
	return answer
}

// heard отмечает, что клиент отозвался.
func (c *connection) heard() {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, answer := range c.probes {
		close(answer)
	}
	c.probes = nil
}

// endSession закрывает соединение отозванной сессии. Команды перестают
// действовать сразу, не дожидаясь закрытия сокета.
func (c *connection) endSession() {
	c.ended.Store(true)
	c.enqueue(outgoing{closeCode: closeCodeSignedOut})
}

// enqueue никогда не ждёт: клиент, который не успевает читать, отключается.
func (c *connection) enqueue(o outgoing) {
	select {
	case c.outbox <- o:
	default:
		c.ws.NetConn().Close()
	}
}

func (c *connection) writeLoop() {
	ping := time.NewTicker(pingInterval)
	defer ping.Stop()
	for {
		select {
		case <-c.done:
			return
		case <-ping.C:
			if err := c.ws.WriteControl(websocket.PingMessage, nil, time.Now().Add(writeTimeout)); err != nil {
				c.ws.NetConn().Close()
				return
			}
		case o := <-c.outbox:
			if o.probe {
				if err := c.ws.WriteControl(websocket.PingMessage, nil, time.Now().Add(writeTimeout)); err != nil {
					c.ws.NetConn().Close()
					return
				}
				continue
			}
			if o.event == nil {
				_ = c.ws.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(o.closeCode, ""), time.Now().Add(writeTimeout))
				time.AfterFunc(closeTimeout, func() { c.ws.NetConn().Close() })
				return
			}
			data, err := encode(o.event)
			if err != nil {
				slog.Error("событие не закодировано", "error", err)
				continue
			}
			_ = c.ws.SetWriteDeadline(time.Now().Add(writeTimeout))
			if err := c.ws.WriteMessage(websocket.TextMessage, data); err != nil {
				c.ws.NetConn().Close()
				return
			}
			// Ping с id игры: ответ на него доказывает, что итог дошёл до клиента.
			if id := resultID(o.event); id != uuid.Nil {
				if err := c.ws.WriteControl(websocket.PingMessage, []byte(id.String()), time.Now().Add(writeTimeout)); err != nil {
					c.ws.NetConn().Close()
					return
				}
			}
		}
	}
}
