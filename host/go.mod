module ipadremote

go 1.24.0

toolchain go1.24.7

replace golang.org/x/sys => github.com/golang/sys v0.34.0

require (
	github.com/go-ole/go-ole v1.3.0
	github.com/moutend/go-wca v0.3.0
	github.com/pion/ice/v4 v4.4.10
	github.com/pion/interceptor v0.1.53
	github.com/pion/rtp v1.10.6
	github.com/pion/webrtc/v4 v4.2.29
)

require (
	github.com/google/uuid v1.6.0 // indirect
	github.com/pion/datachannel v1.6.4 // indirect
	github.com/pion/dtls/v3 v3.1.16 // indirect
	github.com/pion/logging v0.2.4 // indirect
	github.com/pion/mdns/v2 v2.2.2 // indirect
	github.com/pion/randutil v0.1.0 // indirect
	github.com/pion/rtcp v1.2.20 // indirect
	github.com/pion/sctp v1.12.1 // indirect
	github.com/pion/sdp/v3 v3.0.20 // indirect
	github.com/pion/srtp/v3 v3.1.3 // indirect
	github.com/pion/stun/v4 v4.0.1 // indirect
	github.com/pion/transport/v5 v5.1.5 // indirect
	github.com/pion/turn/v5 v5.1.3 // indirect
	github.com/wlynxg/anet v0.0.5 // indirect
	golang.org/x/crypto v0.48.0 // indirect
	golang.org/x/net v0.50.0 // indirect
	golang.org/x/sys v0.41.0 // indirect
	golang.org/x/time v0.14.0 // indirect
)

replace golang.org/x/crypto => github.com/golang/crypto v0.40.0

replace golang.org/x/net => github.com/golang/net v0.42.0

replace golang.org/x/text => github.com/golang/text v0.27.0

replace golang.org/x/sync => github.com/golang/sync v0.16.0

replace golang.org/x/term => github.com/golang/term v0.33.0

replace golang.org/x/time => github.com/golang/time v0.12.0

replace golang.org/x/mod => github.com/golang/mod v0.26.0
