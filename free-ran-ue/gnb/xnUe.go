package gnb

import (
	"net"
	"sync"

	"github.com/free-ran-ue/free-ran-ue/v2/constant"
)

type XnUe struct {
	imsi      string
	sessionID int64
	ranUeID   int64

	ulTeid []byte
	dlTeid []byte

	mu               sync.Mutex
	dataPlaneAddress *net.UDPAddr
	released         bool
}

func NewXnUe(imsi string, dlTeid []byte, dataPlaneAddress *net.UDPAddr) *XnUe {
	return &XnUe{
		imsi:      imsi,
		sessionID: constant.PDU_SESSION_ID,

		ulTeid: []byte{},
		dlTeid: dlTeid,

		dataPlaneAddress: dataPlaneAddress,
	}
}

func (x *XnUe) Release(teidGenerator *TeidGenerator) {
	teidGenerator.ReleaseTeid(x.dlTeid)
}

func (x *XnUe) GetIMSI() string {
	return x.imsi
}

func (x *XnUe) GetUlTeid() []byte {
	return x.ulTeid
}

func (x *XnUe) GetDlTeid() []byte {
	return x.dlTeid
}

func (x *XnUe) GetDataPlaneAddress() *net.UDPAddr {
	x.mu.Lock()
	defer x.mu.Unlock()
	return x.dataPlaneAddress
}

func (x *XnUe) SetUlTeid(ulTeid []byte) {
	x.ulTeid = ulTeid
}
