package lan

import (
	"encoding/json"
	"errors"
	"fmt"

	"github.com/kobri-sh/kobrish/pkg/store"
)

// Over a Conn, one device merges (the one that dialed, or the one that
// joined when pairing) and the other answers:
//
//	merger   -> {device, name}
//	answerer -> {device, name, data}   its shared data
//	merger   -> {data}                 the merged data
//	answerer -> {ok}                   applied
//
// Both then apply the merged data (store.MergePeer / ApplyPeer).

// Peer is a device on the other end.
type Peer struct {
	Device string `json:"device"`
	Name   string `json:"name,omitempty"`
	Inst   string `json:"inst,omitempty"` // of the dialog it runs in (lan.Announcement)
}

type msg struct {
	Peer
	Data *store.Data `json:"data,omitempty"`
	OK   bool        `json:"ok,omitempty"`
}

// ErrSameDevice: the other side is this device (another window of it).
var ErrSameDevice = errors.New("lan: that is this device")

func (c *Conn) sendMsg(m msg) error {
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	return c.Send(b)
}

func (c *Conn) recvMsg() (msg, error) {
	var m msg
	b, err := c.Recv()
	if err != nil {
		return m, err
	}
	if err := json.Unmarshal(b, &m); err != nil {
		return m, fmt.Errorf("%w: %v", ErrProtocol, err)
	}
	return m, nil
}

// Merge runs the merging side. merge gets the peer's shared data and returns
// the merged result; once Merge returns without an error the peer has applied
// it, and the caller applies it too.
func Merge(c *Conn, me Peer, merge func(Peer, *store.Data) (*store.Data, error)) (p Peer, err error) {
	defer closeOnErr(c, &err)
	if err := c.sendMsg(msg{Peer: me}); err != nil {
		return Peer{}, err
	}
	m, err := c.recvMsg()
	if err != nil {
		return Peer{}, err
	}
	if m.Device == "" || m.Data == nil {
		return Peer{}, ErrProtocol
	}
	if m.Device == me.Device {
		return m.Peer, ErrSameDevice
	}
	merged, err := merge(m.Peer, m.Data)
	if err != nil {
		return m.Peer, err
	}
	if err := c.sendMsg(msg{Data: merged}); err != nil {
		return m.Peer, err
	}
	ack, err := c.recvMsg()
	if err != nil {
		return m.Peer, err
	}
	if !ack.OK {
		return m.Peer, ErrProtocol
	}
	return m.Peer, nil
}

// Answer runs the other side: snapshot gives this device's shared data for
// the peer, apply takes the merged result over.
func Answer(c *Conn, me Peer, snapshot func(Peer) (*store.Data, error), apply func(Peer, *store.Data) error) (p Peer, err error) {
	defer closeOnErr(c, &err)
	m, err := c.recvMsg()
	if err != nil {
		return Peer{}, err
	}
	if m.Device == "" {
		return Peer{}, ErrProtocol
	}
	if m.Device == me.Device {
		return m.Peer, ErrSameDevice
	}
	peer := m.Peer
	d, err := snapshot(peer)
	if err != nil {
		return peer, err
	}
	if err := c.sendMsg(msg{Peer: me, Data: d}); err != nil {
		return peer, err
	}
	if m, err = c.recvMsg(); err != nil {
		return peer, err
	}
	if m.Data == nil {
		return peer, ErrProtocol
	}
	if err := apply(peer, m.Data); err != nil {
		return peer, err
	}
	return peer, c.sendMsg(msg{OK: true})
}

// closeOnErr ends the connection when a side gives up, so the other side
// doesn't wait for its timeout.
func closeOnErr(c *Conn, err *error) {
	if *err != nil {
		c.Close()
	}
}
