// Copyright 2026 RelyChan Pte. Ltd
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package gohttpc

import (
	"context"
	"net"
	"strconv"
	"sync"
	"time"

	"github.com/hasura/gotel/otelutils"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
	semconv "go.opentelemetry.io/otel/semconv/v1.40.0"
)

func transportDialContext(
	dialer *net.Dialer,
) func(context.Context, string, string) (net.Conn, error) {
	return func(ctx context.Context, network string, address string) (net.Conn, error) {
		createdTime := time.Now()

		conn, err := dialer.DialContext(ctx, network, address)
		if err != nil {
			return nil, err
		}

		metrics := GetHTTPClientMetrics()
		metricAttrSet := metric.WithAttributeSet(connectionAttributes(address, conn.RemoteAddr()))

		connMetric := &connWithMetric{
			Conn: conn,
			end: func() {
				metrics.OpenConnections.Add(ctx, -1, metricAttrSet)
				metrics.ConnectionDuration.Record(
					ctx,
					time.Since(createdTime).Seconds(),
					metricAttrSet,
				)
			},
		}

		metrics.OpenConnections.Add(ctx, 1, metricAttrSet)

		return connMetric, nil
	}
}

// connectionAttributes returns the metric attributes of a connection.
// server.address is the host name without the port, as in the request metrics.
// network.peer.address is the IP address of the remote peer, and the port is in network.peer.port.
func connectionAttributes(address string, remoteAddr net.Addr) attribute.Set {
	attrs := make([]attribute.KeyValue, 0, 4)

	host, port, err := otelutils.SplitHostPort(address, "")
	if err != nil {
		host = address
	}

	attrs = append(attrs, semconv.ServerAddress(host))

	if port > 0 {
		attrs = append(attrs, semconv.ServerPort(port))
	}

	if remoteAddr != nil {
		peerHost, peerPort, err := net.SplitHostPort(remoteAddr.String())
		if err != nil {
			attrs = append(attrs, semconv.NetworkPeerAddress(remoteAddr.String()))
		} else {
			attrs = append(attrs, semconv.NetworkPeerAddress(peerHost))

			p, err := strconv.Atoi(peerPort)
			if err == nil && p > 0 {
				attrs = append(attrs, semconv.NetworkPeerPort(p))
			}
		}
	}

	return attribute.NewSet(attrs...)
}

// connWithMetric wraps a net.Conn to decrement the counter on close.
type connWithMetric struct {
	net.Conn

	end       func()
	closeOnce sync.Once
}

// Close closes the connection. The metrics are recorded once, even if Close is called again.
func (c *connWithMetric) Close() error {
	c.closeOnce.Do(c.end)

	return c.Conn.Close()
}
