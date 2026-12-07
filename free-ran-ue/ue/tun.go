package ue

import (
	"context"
	"fmt"
	"io"
	"net"
	"os/exec"
	"strconv"
	"sync"

	"github.com/songgao/water"
)

func bringUpUeTunnelDevice(ueTunnelDeviceName string, ip string) (*water.Interface, error) {
	tunCfg := water.Config{
		DeviceType: water.TUN,
	}
	tunCfg.Name = ueTunnelDeviceName

	tun, err := water.New(tunCfg)
	if err != nil {
		return nil, fmt.Errorf("error creating tunnel device: %v", err)
	}

	cmds := [][]string{
		{"ip", "addr", "add", fmt.Sprintf("%s/32", ip), "dev", ueTunnelDeviceName},
		{"ip", "link", "set", "dev", ueTunnelDeviceName, "up"},
	}

	for _, cmd := range cmds {
		if err := exec.Command(cmd[0], cmd[1:]...).Run(); err != nil {
			_ = tun.Close()
			return nil, fmt.Errorf("error bringing up tunnel device: %v", err)
		}
	}

	return tun, nil
}

type sessionDataPlane struct {
	conn         net.Conn
	tun          *water.Interface
	removeRoutes func()
}

func (s sessionDataPlane) close() {
	_ = s.conn.Close()
	if s.tun != nil {
		if s.removeRoutes != nil {
			s.removeRoutes()
		}
		_ = s.tun.Close()
	}
}

func (u *Ue) openSessionDataPlane(tunnelName, ueIP, ranIP string, port int, localIP string) (sessionDataPlane, error) {
	conn, err := u.dialRanDataPlane(ranIP, port, localIP)
	if err != nil {
		return sessionDataPlane{}, err
	}
	session := sessionDataPlane{conn: conn}
	if u.ignoreSetupTunnel {
		return session, nil
	}

	if net.ParseIP(ueIP).To4() == nil {
		session.close()
		return sessionDataPlane{}, fmt.Errorf("missing PDU session IPv4 address for %s", tunnelName)
	}
	session.tun, err = bringUpUeTunnelDevice(tunnelName, ueIP)
	if err == nil {
		session.removeRoutes, err = addSessionRoutes(tunnelName, ueIP)
	}
	if err != nil {
		session.close()
		return sessionDataPlane{}, err
	}
	u.TunLog.Infof("Tunnel %s has IP %s and uses RAN %s", tunnelName, ueIP, conn.RemoteAddr())
	return session, nil
}

func (u *Ue) startSessionDataPlanes(ctx context.Context, wg *sync.WaitGroup, secondIP string) error {
	first, err := u.openSessionDataPlane(u.ueTunnelDeviceName, u.ueIp, u.ranDataPlaneIp, u.ranDataPlanePort, u.localDataPlaneIp)
	if err != nil {
		return fmt.Errorf("set up first PDU session data plane: %w", err)
	}
	secondName := u.ueTunnelDeviceName2
	if secondName == "" {
		secondName = u.ueTunnelDeviceName + "-2"
	}
	ranIP, port, localIP := u.ranDataPlaneIp, u.ranDataPlanePort2, u.localDataPlaneIp
	if u.isNrdcEnabled() {
		ranIP, port, localIP = u.nrdc.dcRanDataPlane.ip, u.nrdc.dcRanDataPlane.port, u.nrdc.dcLocalDataPlaneIp
	}
	second, err := u.openSessionDataPlane(secondName, secondIP, ranIP, port, localIP)
	if err != nil {
		first.close()
		return fmt.Errorf("set up second PDU session data plane: %w", err)
	}
	u.ranDataPlaneConn = first.conn

	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	u.stopSessionDataPlanes = func() {
		cancel()
		<-done
	}
	wg.Go(func() {
		defer close(done)
		defer cancel()
		var forwarding sync.WaitGroup
		for _, session := range []sessionDataPlane{first, second} {
			if session.tun == nil {
				continue
			}
			forwarding.Go(func() {
				u.forwardSessionPackets(ctx, session.conn, session.tun)
			})
			forwarding.Go(func() {
				u.forwardSessionPackets(ctx, session.tun, session.conn)
			})
		}
		<-ctx.Done()
		first.close()
		second.close()
		forwarding.Wait()
	})
	return nil
}

func (u *Ue) forwardSessionPackets(ctx context.Context, dst io.Writer, src io.Reader) {
	buffer := make([]byte, 4096)
	for {
		n, err := src.Read(buffer)
		if err == nil {
			if n == 0 || buffer[0]>>4 != 4 {
				continue
			}
			_, err = dst.Write(buffer[:n])
		}
		if err != nil {
			if ctx.Err() == nil {
				u.TunLog.Warnf("PDU session packet forwarding stopped: %v", err)
			}
			return
		}
	}
}

func addSessionRoutes(tunnelName, ueIP string) (func(), error) {
	tunnel, err := net.InterfaceByName(tunnelName)
	if err != nil {
		return nil, err
	}
	// Keep the container's main default route for the UDP transport to the gNB.
	table := strconv.Itoa(10000 + tunnel.Index)
	commands := [][]string{
		{"route", "add", "default", "dev", tunnelName, "table", table},
		{"rule", "add", "oif", tunnelName, "lookup", table},
		{"rule", "add", "from", ueIP + "/32", "lookup", table},
	}
	added := 0
	remove := func() {
		for i := added - 1; i >= 0; i-- {
			args := append([]string{commands[i][0], "del"}, commands[i][2:]...)
			_ = exec.Command("ip", args...).Run()
		}
	}
	for _, args := range commands {
		if output, err := exec.Command("ip", args...).CombinedOutput(); err != nil {
			remove()
			return nil, fmt.Errorf("configure routes for %s: %w (%s)", tunnelName, err, output)
		}
		added++
	}
	return remove, nil
}

func bringDownUeTunnelDevice(ueTunnelDeviceName string) error {
	cmds := [][]string{
		{"ip", "link", "set", "dev", ueTunnelDeviceName, "down"},
		{"ip", "addr", "flush", "dev", ueTunnelDeviceName},
		{"ip", "link", "delete", "dev", ueTunnelDeviceName},
	}

	for _, cmd := range cmds {
		if err := exec.Command(cmd[0], cmd[1:]...).Run(); err != nil {
			return fmt.Errorf("error bringing down tunnel device: %v", err)
		}
	}

	return nil
}
