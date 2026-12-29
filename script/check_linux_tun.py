"""Exercise TUN handoff in a fresh Linux network namespace on a disposable runner."""

import array
import fcntl
import os
import re
import socket
import struct
import subprocess
import sys
import time


def check_isolation():
    if os.readlink("/proc/1/ns/net") == os.readlink("/proc/self/ns/net"):
        raise RuntimeError("Run under unshare --net")
    if socket.if_nameindex() != [(1, "lo")]:
        raise RuntimeError("Expected an isolated network with loopback only")


def send_tun(channel):
    dev = os.open("/dev/net/tun", os.O_RDWR | os.O_NONBLOCK | os.O_CLOEXEC)
    try:
        # TUNSETIFF, IFF_TUN | IFF_NO_PI | IFF_TUN_EXCL
        request = struct.pack("16sH22x", b"porostest%d", 0x9001)
        reply = fcntl.ioctl(dev, 0x400454CA, request)
        name = reply.split(bytes([0]), 1)[0].decode("ascii")
        if not name.startswith("porostest") or not name[9:].isdigit():
            raise RuntimeError("Unexpected device name")
        for args in (
            ["link", "set", "lo", "up"],
            ["addr", "add", "192.0.2.1/29", "dev", name],
            ["-6", "addr", "add", "2001:db8:1::1/64", "dev", name, "nodad"],
            ["link", "set", name, "mtu", "1500", "up"],
        ):
            subprocess.run(["/usr/sbin/ip", *args], check=True, timeout=4)
        rights = [(socket.SOL_SOCKET, socket.SCM_RIGHTS, array.array("i", [dev]))]
        channel.sendmsg([bytes([1])], rights)
    finally:
        os.close(dev)


def verify_handoff(code, output):
    root = "TestExternalTunHandoff"
    dual = root + "/dual-stack"
    required = {root, root + "/datagram", dual, dual + "/udp6"}
    required.update(f"{dual}/{test}{family}" for family in ("4", "6") for test in ("tcp", "dns-udp", "dns-tcp"))
    passed = {match[1] for line in output.splitlines()
              if (match := re.fullmatch(r"--- PASS: (\S+) \([0-9]+(?:\.[0-9]+)?s\)", line.strip()))}
    missing = required - passed
    if code != 0 or missing:
        raise RuntimeError(f"TUN handoff did not complete (exit {code}, missing {sorted(missing)})")


def main(binary):
    uid, gid = int(os.environ["SUDO_UID"]), int(os.environ["SUDO_GID"])
    if uid <= 0 or gid <= 0:
        raise RuntimeError("The test core must be unprivileged")
    check_isolation()
    server, client = socket.socketpair(socket.AF_UNIX, socket.SOCK_SEQPACKET)
    with server:
        send_tun(server)
    env = {"PATH": "/usr/bin:/bin", "POROS_TEST_TUN_HANDOFF": "1", "HOME": "/nonexistent"}
    command = [binary, "-test.v", "-test.run", "^TestExternalTunHandoff$", "-test.timeout=22s"]
    with client:
        with subprocess.Popen(
            command, user=uid, group=gid, extra_groups=[], cwd="/", stdin=client,
            stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True, env=env,
        ) as test:
            client.close()
            try:
                output, _ = test.communicate(timeout=29)
                print(output, end="")
                verify_handoff(test.returncode, output)
            finally:
                if test.poll() is None:
                    test.kill()
                    test.wait(timeout=3)
    for _ in range(25):
        if socket.if_nameindex() == [(1, "lo")]:
            break
        time.sleep(0.04)
    check_isolation()
    print("The unprivileged test core released the TUN device")


if __name__ == "__main__":
    main(sys.argv[1])
