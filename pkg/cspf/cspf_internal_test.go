// Copyright (c) 2022 NTT Communications Corporation
//
// This software is released under the MIT License.
// see https://github.com/nttcom/pola/blob/main/LICENSE

package cspf

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nttcom/pola/pkg/table"
)

const (
	cspfInternalTestGhostRouterID = "GHOST"
	cspfInternalTestInvalidSID    = "not-an-address"
	cspfInternalTestOverrideSID   = "2001:db8::ffff"
)

var (
	cspfInternalTestPlaneV4SRMPLS = table.Plane{Family: table.AFIPv4, DataPlane: table.DPSRMPLS}
	cspfInternalTestPlaneV6SRMPLS = table.Plane{Family: table.AFIPv6, DataPlane: table.DPSRMPLS}
	cspfInternalTestPlaneV6SRv6   = table.Plane{Family: table.AFIPv6, DataPlane: table.DPSRv6}
)

// testSPF computes a path using the same SPF logic as Compute, without
// the Request/profile setup.
func testSPF(ted *table.LsTED, src, dst string, plane table.Plane, metric table.MetricType) ([]table.Segment, error) {
	p, err := newProfile(ted, Request{Plane: plane, Metric: metric})
	if err != nil {
		return nil, err
	}

	return spf(src, dst, p, ted.Nodes)
}

var (
	cspfInternalTestLocalIPv4  = netip.MustParseAddr("192.0.2.101")
	cspfInternalTestRemoteIPv4 = netip.MustParseAddr("192.0.2.102")
	cspfInternalTestLocalIPv6  = netip.MustParseAddr("2001:db8:f::1")
	cspfInternalTestRemoteIPv6 = netip.MustParseAddr("2001:db8:f::2")
)

func cspfInternalTestSRMPLSNode(routerID string, sidIndex uint32) *table.LsNode {
	return &table.LsNode{
		RouterID:  routerID,
		SrgbBegin: 16000,
		Prefixes: []*table.LsPrefix{
			{Prefix: netip.MustParsePrefix("192.0.2.1/32"), SIDs: []table.PrefixSID{{Index: sidIndex}}},
		},
	}
}

func cspfInternalTestMPLSSeg(sidIndex uint32) table.Segment {
	return table.NewSegmentSRMPLS(16000 + sidIndex)
}

func cspfInternalTestSRv6Node() *table.LsNode {
	return &table.LsNode{
		RouterID: "A",
		SRv6SIDs: []*table.LsSrv6SID{
			{
				Sids:             []string{"2001:db8::a"},
				EndpointBehavior: table.EndpointBehavior{Behavior: table.BehaviorEND},
				SIDStructure:     &table.SIDStructure{LocalBlock: 32, LocalNode: 16, LocalFunc: 16, LocalArg: 0},
			},
		},
	}
}

var cspfInternalTestLoopback = netip.MustParseAddr("2001:db8:ffff::a")

func cspfInternalTestWithLoopback(n *table.LsNode) *table.LsNode {
	n.Prefixes = append(n.Prefixes, &table.LsPrefix{Prefix: netip.PrefixFrom(cspfInternalTestLoopback, 128)})

	return n
}

func cspfInternalTestSRv6DefaultSeg(sid string) table.SegmentSRv6 {
	return table.SegmentSRv6{
		Sid:       table.SRv6SID(netip.MustParseAddr(sid)),
		Behavior:  table.BehaviorEND,
		Structure: &table.SIDStructure{LocalBlock: 32, LocalNode: 16, LocalFunc: 16},
	}
}

// cspfInternalTestDualStackSRMPLSNode advertises independent IPv4 and IPv6
// Prefix-SIDs so a test can tell which family's label was resolved.
func cspfInternalTestDualStackSRMPLSNode(routerID string, v4SidIndex, v6SidIndex uint32) *table.LsNode {
	return &table.LsNode{
		RouterID:  routerID,
		SrgbBegin: 16000,
		Prefixes: []*table.LsPrefix{
			{Prefix: netip.MustParsePrefix("192.0.2.1/32"), SIDs: []table.PrefixSID{{Index: v4SidIndex}}},
			{Prefix: netip.MustParsePrefix("2001:db8::1/128"), SIDs: []table.PrefixSID{{Index: v6SidIndex}}},
		},
	}
}

func cspfInternalTestNodeWithoutSID(routerID string) *table.LsNode {
	return &table.LsNode{RouterID: routerID}
}

func cspfInternalTestConnect(local, remote *table.LsNode) {
	local.Links = append(local.Links, &table.LsLink{
		Local:   table.LinkEndpoint{Node: local, IPv4: cspfInternalTestLocalIPv4},
		Remote:  table.LinkEndpoint{Node: remote, IPv4: cspfInternalTestRemoteIPv4},
		Metrics: []*table.Metric{table.NewMetric(table.IGPMetric, 1)},
	})
}

func cspfInternalTestBuildTED(nodes ...*table.LsNode) *table.LsTED {
	m := make(map[string]*table.LsNode, len(nodes))
	for _, n := range nodes {
		m[n.RouterID] = n
	}

	return &table.LsTED{Nodes: m}
}

func TestCSPF_Errors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		buildTED func() *table.LsTED
		src, dst string
		metric   table.MetricType
		wantErr  string
	}{
		{
			name: "requested metric is not defined on a traversed link",
			buildTED: func() *table.LsTED {
				a, b := cspfInternalTestSRMPLSNode("A", 0), cspfInternalTestSRMPLSNode("B", 1)
				cspfInternalTestConnect(a, b)

				return cspfInternalTestBuildTED(a, b)
			},
			src: "A", dst: "B", metric: table.TEMetric,
			wantErr: "metric METRIC_TYPE_TE not defined",
		},
		{
			name: "source node has no Node SID",
			buildTED: func() *table.LsTED {
				a, b := cspfInternalTestNodeWithoutSID("A"), cspfInternalTestSRMPLSNode("B", 0)
				cspfInternalTestConnect(a, b)

				return cspfInternalTestBuildTED(a, b)
			},
			src: "A", dst: "B", metric: table.IGPMetric,
			wantErr: "node doesn't have a ipv4 Prefix-SID for algorithm 0",
		},
		{
			name: "a newly discovered neighbor has no Node SID",
			buildTED: func() *table.LsTED {
				a, b := cspfInternalTestSRMPLSNode("A", 0), cspfInternalTestNodeWithoutSID("B")
				cspfInternalTestConnect(a, b)

				return cspfInternalTestBuildTED(a, b)
			},
			src: "A", dst: "B", metric: table.IGPMetric,
			wantErr: "node doesn't have a ipv4 Prefix-SID for algorithm 0",
		},
		{
			name: "destination router is absent from the TED",
			buildTED: func() *table.LsTED {
				return cspfInternalTestBuildTED(cspfInternalTestSRMPLSNode("A", 0))
			},
			src: "A", dst: "Z", metric: table.IGPMetric,
			wantErr: "destination router Z not found in TED",
		},
		{
			name: "destination is unreachable from the source",
			buildTED: func() *table.LsTED {
				return cspfInternalTestBuildTED(cspfInternalTestSRMPLSNode("A", 0), cspfInternalTestSRMPLSNode("B", 1))
			},
			src: "A", dst: "B", metric: table.IGPMetric,
			wantErr: errNextNodeNotFound,
		},
		{
			name: "source router is absent from the TED",
			buildTED: func() *table.LsTED {
				return cspfInternalTestBuildTED(cspfInternalTestSRMPLSNode("A", 0))
			},
			src: "Z", dst: "A", metric: table.IGPMetric,
			wantErr: "source router Z not found in TED",
		},
		{
			name: "source router check takes priority when both endpoints are absent",
			buildTED: func() *table.LsTED {
				return cspfInternalTestBuildTED(cspfInternalTestSRMPLSNode("A", 0))
			},
			src: "Y", dst: "Z", metric: table.IGPMetric,
			wantErr: "source router Y not found in TED",
		},
		{
			name: "a router registered as a nil node is treated as absent from the TED",
			buildTED: func() *table.LsTED {
				return &table.LsTED{Nodes: map[string]*table.LsNode{"A": nil}}
			},
			src: "A", dst: "A", metric: table.IGPMetric,
			wantErr: "source router A not found in TED",
		},
		{
			name: "a dangling adjacency reached during exploration does not panic",
			buildTED: func() *table.LsTED {
				// GHOST is deliberately left out of ted.Nodes while remaining on the links,
				// simulating a TED inconsistency.
				a, ghost, d := cspfInternalTestSRMPLSNode("A", 0), cspfInternalTestSRMPLSNode(cspfInternalTestGhostRouterID, 1), cspfInternalTestSRMPLSNode("D", 3)
				cspfInternalTestConnect(a, ghost)
				cspfInternalTestConnect(ghost, d)

				return cspfInternalTestBuildTED(a, d)
			},
			src: "A", dst: "D", metric: table.IGPMetric,
			wantErr: errNextNodeNotFound,
		},
		{
			name: "a link with a nil remote node is skipped instead of panicking",
			buildTED: func() *table.LsTED {
				a, d := cspfInternalTestSRMPLSNode("A", 0), cspfInternalTestSRMPLSNode("D", 3)
				a.Links = append(a.Links, &table.LsLink{Local: table.LinkEndpoint{Node: a}})

				return cspfInternalTestBuildTED(a, d)
			},
			src: "A", dst: "D", metric: table.IGPMetric,
			wantErr: errNextNodeNotFound,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			ted := tt.buildTED()
			got, err := testSPF(ted, tt.src, tt.dst, cspfInternalTestPlaneV4SRMPLS, tt.metric)
			assert.Nil(t, got)
			assert.EqualError(t, err, tt.wantErr)
		})
	}
}

func TestCSPF_TopologyLimitationClassification(t *testing.T) {
	t.Parallel()

	linear := func() *table.LsTED {
		a, b := cspfInternalTestSRMPLSNode("A", 0), cspfInternalTestSRMPLSNode("B", 1)
		cspfInternalTestConnect(a, b)

		return cspfInternalTestBuildTED(a, b)
	}

	tests := []struct {
		name       string
		run        func() error
		wantReason string
	}{
		{"an unreachable destination", func() error {
			_, err := testSPF(cspfInternalTestBuildTED(cspfInternalTestSRMPLSNode("A", 0), cspfInternalTestSRMPLSNode("B", 1)), "A", "B", cspfInternalTestPlaneV4SRMPLS, table.IGPMetric)
			return err
		}, reasonDestinationUnreachable},
		{"a metric absent from a traversed link", func() error {
			_, err := testSPF(linear(), "A", "B", cspfInternalTestPlaneV4SRMPLS, table.TEMetric)
			return err
		}, reasonMetricNotCarried},
		{"a node without a Node SID", func() error {
			a, b := cspfInternalTestNodeWithoutSID("A"), cspfInternalTestSRMPLSNode("B", 0)
			cspfInternalTestConnect(a, b)
			_, err := testSPF(cspfInternalTestBuildTED(a, b), "A", "B", cspfInternalTestPlaneV4SRMPLS, table.IGPMetric)

			return err
		}, reasonTEDDataIncomplete},
		{"a scope address family absent from every link", func() error {
			// Both nodes have a viable IPv6 segment; only the link is IPv4-only,
			// isolating the edge filter from node-segment resolution.
			a := cspfInternalTestDualStackSRMPLSNode("A", 0, 10)
			b := cspfInternalTestDualStackSRMPLSNode("B", 1, 11)
			cspfInternalTestConnect(a, b)
			_, err := testSPF(cspfInternalTestBuildTED(a, b), "A", "B", cspfInternalTestPlaneV6SRMPLS, table.IGPMetric)

			return err
		}, reasonDestinationUnreachable},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			err := tt.run()
			require.Error(t, err)

			var topoLimit *TopologyLimitationError
			require.ErrorAs(t, err, &topoLimit)
			assert.Equal(t, tt.wantReason, topoLimit.Reason)
		})
	}
}

func TestUpdateNeighborCosts_UnknownCalcNode(t *testing.T) {
	t.Parallel()

	err := updateNeighborCosts("Z", map[string]*node{}, map[string]*table.LsNode{}, profile{plane: cspfInternalTestPlaneV4SRMPLS, metric: table.IGPMetric})
	assert.EqualError(t, err, "router Z not found in TED")
}

func TestLinkUsable(t *testing.T) {
	t.Parallel()

	a, b := cspfInternalTestSRMPLSNode("A", 0), cspfInternalTestSRMPLSNode("B", 1)

	tests := []struct {
		name  string
		link  *table.LsLink
		scope table.Plane
		want  bool
	}{
		{
			name:  "IPv4-only link is usable under an IPv4 scope",
			link:  &table.LsLink{Local: table.LinkEndpoint{Node: a, IPv4: cspfInternalTestLocalIPv4}, Remote: table.LinkEndpoint{Node: b, IPv4: cspfInternalTestRemoteIPv4}},
			scope: cspfInternalTestPlaneV4SRMPLS,
			want:  true,
		},
		{
			name:  "IPv4-only link is not usable under an IPv6 scope",
			link:  &table.LsLink{Local: table.LinkEndpoint{Node: a, IPv4: cspfInternalTestLocalIPv4}, Remote: table.LinkEndpoint{Node: b, IPv4: cspfInternalTestRemoteIPv4}},
			scope: cspfInternalTestPlaneV6SRMPLS,
			want:  false,
		},
		{
			name:  "IPv6-only link is usable under an IPv6 scope",
			link:  &table.LsLink{Local: table.LinkEndpoint{Node: a, IPv6: cspfInternalTestLocalIPv6}, Remote: table.LinkEndpoint{Node: b, IPv6: cspfInternalTestRemoteIPv6}},
			scope: cspfInternalTestPlaneV6SRv6,
			want:  true,
		},
		{
			name:  "IPv6-only link is not usable under an IPv4 scope",
			link:  &table.LsLink{Local: table.LinkEndpoint{Node: a, IPv6: cspfInternalTestLocalIPv6}, Remote: table.LinkEndpoint{Node: b, IPv6: cspfInternalTestRemoteIPv6}},
			scope: cspfInternalTestPlaneV4SRMPLS,
			want:  false,
		},
		{
			name: "a dual-stack link is usable under either scope",
			link: &table.LsLink{
				Local:  table.LinkEndpoint{Node: a, IPv4: cspfInternalTestLocalIPv4, IPv6: cspfInternalTestLocalIPv6},
				Remote: table.LinkEndpoint{Node: b, IPv4: cspfInternalTestRemoteIPv4, IPv6: cspfInternalTestRemoteIPv6},
			},
			scope: cspfInternalTestPlaneV6SRMPLS,
			want:  true,
		},
		{
			name:  "an address advertised on only one side is not usable in that family",
			link:  &table.LsLink{Local: table.LinkEndpoint{Node: a, IPv4: cspfInternalTestLocalIPv4}, Remote: table.LinkEndpoint{Node: b}},
			scope: cspfInternalTestPlaneV4SRMPLS,
			want:  false,
		},
		{
			name:  "an unnumbered link with no address in either family is usable under any scope",
			link:  &table.LsLink{Local: table.LinkEndpoint{Node: a}, Remote: table.LinkEndpoint{Node: b}},
			scope: cspfInternalTestPlaneV6SRv6,
			want:  true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, linkUsable(&table.LsNode{Links: []*table.LsLink{tt.link}}, tt.link, tt.scope))
		})
	}
}

func TestBuildWaypointSegment(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name           string
		node           *table.LsNode
		explicitSID    string
		scope          table.Plane
		want           table.Segment
		wantErr        string
		wantTopoReason string
	}{
		{
			name:        "empty SID falls back to the node's default SR-MPLS segment",
			node:        cspfInternalTestSRMPLSNode("A", 0),
			explicitSID: "",
			scope:       cspfInternalTestPlaneV4SRMPLS,
			want:        cspfInternalTestMPLSSeg(0),
		},
		{
			name:        "empty SID falls back to the node's default SRv6 segment",
			node:        cspfInternalTestSRv6Node(),
			explicitSID: "",
			scope:       cspfInternalTestPlaneV6SRv6,
			want:        cspfInternalTestSRv6DefaultSeg("2001:db8::a"),
		},
		{
			name:           "empty SID returns an error when the node has no Node SID",
			node:           cspfInternalTestNodeWithoutSID("A"),
			explicitSID:    "",
			scope:          cspfInternalTestPlaneV6SRv6,
			wantErr:        "node doesn't have a Node SID",
			wantTopoReason: reasonTEDDataIncomplete,
		},
		{
			// The NAI is the owner's IPv6 loopback (RFC 9603 §4.3.1), not the SID.
			name:        "an unadvertised explicit SID is opaque and keeps the node NAI",
			node:        cspfInternalTestWithLoopback(cspfInternalTestSRv6Node()),
			explicitSID: cspfInternalTestOverrideSID,
			scope:       cspfInternalTestPlaneV6SRv6,
			want: table.SegmentSRv6{
				Sid:       table.SRv6SID(netip.MustParseAddr(cspfInternalTestOverrideSID)),
				LocalAddr: cspfInternalTestLoopback,
				Behavior:  table.BehaviorOpaque,
			},
		},
		{
			// RFC 8986: BehaviorUN indicates a uSID carrier and must set USid=true.
			name: "an advertised uN explicit SID sets the uSID flag",
			node: cspfInternalTestWithLoopback(&table.LsNode{
				RouterID: "A",
				SRv6SIDs: []*table.LsSrv6SID{
					{
						Sids:             []string{cspfInternalTestOverrideSID},
						EndpointBehavior: table.EndpointBehavior{Behavior: table.BehaviorUN},
						SIDStructure:     &table.SIDStructure{LocalBlock: 32, LocalNode: 16, LocalFunc: 16, LocalArg: 0},
					},
				},
			}),
			explicitSID: cspfInternalTestOverrideSID,
			scope:       cspfInternalTestPlaneV6SRv6,
			want: table.SegmentSRv6{
				Sid:       table.SRv6SID(netip.MustParseAddr(cspfInternalTestOverrideSID)),
				LocalAddr: cspfInternalTestLoopback,
				Behavior:  table.BehaviorUN,
				Structure: &table.SIDStructure{LocalBlock: 32, LocalNode: 16, LocalFunc: 16},
				USid:      true,
			},
		},
		{
			name:        "invalid explicit SID returns a parse error under SRv6 scope",
			node:        cspfInternalTestSRv6Node(),
			explicitSID: cspfInternalTestInvalidSID,
			scope:       cspfInternalTestPlaneV6SRv6,
			wantErr:     `invalid explicit SID "not-an-address": ParseAddr("not-an-address"): unable to parse IP`,
		},
		{
			name:        "explicit SID under SR-MPLS scope overrides the node's default label",
			node:        cspfInternalTestSRMPLSNode("A", 0),
			explicitSID: "20000",
			scope:       cspfInternalTestPlaneV4SRMPLS,
			want:        table.NewSegmentSRMPLS(20000),
		},
		{
			name:        "non-numeric explicit SID under SR-MPLS scope returns a parse error",
			node:        cspfInternalTestSRMPLSNode("A", 0),
			explicitSID: cspfInternalTestInvalidSID,
			scope:       cspfInternalTestPlaneV4SRMPLS,
			wantErr:     `invalid explicit SID "not-an-address": strconv.ParseUint: parsing "not-an-address": invalid syntax`,
		},
		{
			name:        "explicit SID exceeding the maximum SR-MPLS label is rejected",
			node:        cspfInternalTestSRMPLSNode("A", 0),
			explicitSID: "1048576",
			scope:       cspfInternalTestPlaneV4SRMPLS,
			wantErr:     `explicit SID "1048576" exceeds the maximum SR-MPLS label 1048575`,
		},
		{
			name:        "IPv4 explicit SID is rejected",
			node:        cspfInternalTestSRv6Node(),
			explicitSID: "10.0.0.1",
			scope:       cspfInternalTestPlaneV6SRv6,
			wantErr:     `explicit SID "10.0.0.1" must be an IPv6 SRv6 SID`,
		},
		{
			name:        "IPv4-mapped explicit SID is rejected",
			node:        cspfInternalTestSRv6Node(),
			explicitSID: "::ffff:10.0.0.1",
			scope:       cspfInternalTestPlaneV6SRv6,
			wantErr:     `explicit SID "::ffff:10.0.0.1" must be an IPv6 SRv6 SID`,
		},
		{
			name:        "explicit SID with an unspecified data plane is rejected",
			node:        cspfInternalTestSRv6Node(),
			explicitSID: cspfInternalTestOverrideSID,
			scope:       table.Plane{Family: table.AFIPv6},
			wantErr:     "data plane must be specified to build a waypoint segment",
		},
		{
			name:        "explicit SRv6 SID on a node without SRv6 SIDs is opaque",
			node:        &table.LsNode{RouterID: "1.1.1.1"},
			explicitSID: cspfInternalTestOverrideSID,
			scope:       cspfInternalTestPlaneV6SRv6,
			want: table.SegmentSRv6{
				Sid:      table.SRv6SID(netip.MustParseAddr(cspfInternalTestOverrideSID)),
				Behavior: table.BehaviorOpaque,
			},
		},
		{
			name:        "empty SID on a non-participating Flex-Algo waypoint is rejected",
			node:        cspfInternalTestSRMPLSNode("A", 0),
			explicitSID: "",
			scope:       table.Plane{Family: table.AFIPv4, DataPlane: table.DPSRMPLS, Algorithm: 128},
			wantErr:     "waypoint router A does not participate in algorithm 128",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, egress, err := buildWaypointSegment(tt.node, tt.explicitSID, profile{plane: tt.scope}, nil)
			if tt.wantErr != "" {
				require.Error(t, err)
				assert.Contains(t, err.Error(), tt.wantErr)

				if tt.wantTopoReason != "" {
					var topoErr *TopologyLimitationError
					require.ErrorAs(t, err, &topoErr)
					assert.Equal(t, tt.wantTopoReason, topoErr.Reason)
				} else {
					var inputErr *InvalidInputError
					require.ErrorAs(t, err, &inputErr)
				}

				return
			}

			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
			assert.Same(t, tt.node, egress)
		})
	}
}

func TestRemoveDuplicateFirst(t *testing.T) {
	t.Parallel()

	segX := table.NewSegmentSRMPLS(100)
	segY := table.NewSegmentSRMPLS(200)

	tests := []struct {
		name     string
		fullList []table.Segment
		section  []table.Segment
		want     []table.Segment
	}{
		{
			name:     "empty fullList leaves the section unchanged",
			fullList: nil,
			section:  []table.Segment{segX, segY},
			want:     []table.Segment{segX, segY},
		},
		{
			name:     "empty section stays empty",
			fullList: []table.Segment{segX},
			section:  []table.Segment{},
			want:     []table.Segment{},
		},
		{
			name:     "section's first segment duplicating fullList's last is dropped",
			fullList: []table.Segment{segX},
			section:  []table.Segment{table.NewSegmentSRMPLS(100), segY},
			want:     []table.Segment{segY},
		},
		{
			name:     "section's first segment differing from fullList's last is kept",
			fullList: []table.Segment{segX},
			section:  []table.Segment{segY},
			want:     []table.Segment{segY},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, removeDuplicateFirst(tt.fullList, tt.section))
		})
	}
}

func TestAppendIfNotDuplicate(t *testing.T) {
	t.Parallel()

	segX := table.NewSegmentSRMPLS(100)
	segY := table.NewSegmentSRMPLS(200)

	tests := []struct {
		name string
		list []table.Segment
		seg  table.Segment
		want []table.Segment
	}{
		{
			name: "appends to an empty list",
			list: nil,
			seg:  segX,
			want: []table.Segment{segX},
		},
		{
			name: "appends when different from the last segment",
			list: []table.Segment{segX},
			seg:  segY,
			want: []table.Segment{segX, segY},
		},
		{
			name: "skips when equal to the last segment",
			list: []table.Segment{segX},
			seg:  table.NewSegmentSRMPLS(100),
			want: []table.Segment{segX},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, appendIfNotDuplicate(tt.list, tt.seg))
		})
	}
}

func TestResolveExplicitSRv6SID(t *testing.T) {
	t.Parallel()

	const (
		nodeSID = "2001:db8:1::"
		endXSID = "2001:db8:1:e::"
	)

	flexPlane := table.Plane{Family: table.AFIPv6, DataPlane: table.DPSRv6, Algorithm: 128}
	flexProfile := profile{
		plane:  flexPlane,
		metric: table.IGPMetric,
		fad:    &table.FlexAlgoDefinition{Algorithm: 128, ExcludeSRLG: []uint32{7}},
	}
	defaultProfile := profile{plane: cspfInternalTestPlaneV6SRv6, metric: table.IGPMetric}

	type topology struct {
		owner, neighbor *table.LsNode
		network         map[string]*table.LsNode
	}

	build := func(algo table.Algorithm, neighborAlgos []table.Algorithm, link func(*table.LsLink)) topology {
		owner := &table.LsNode{
			RouterID:     "W",
			SRAlgorithms: []table.Algorithm{128},
			SRv6SIDs: []*table.LsSrv6SID{
				{Sids: []string{nodeSID}, EndpointBehavior: table.EndpointBehavior{Behavior: table.BehaviorEND, Algorithm: uint8(algo)}},
			},
		}
		neighbor := &table.LsNode{RouterID: "N", SRAlgorithms: neighborAlgos}
		l := &table.LsLink{
			Local:   table.LinkEndpoint{Node: owner, IPv6: cspfInternalTestLocalIPv6},
			Remote:  table.LinkEndpoint{Node: neighbor, IPv6: cspfInternalTestRemoteIPv6},
			Metrics: []*table.Metric{table.NewMetric(table.IGPMetric, 1)},
			Srv6EndXSIDs: []*table.Srv6EndXSID{
				{Sids: []string{endXSID}, EndpointBehavior: table.EndpointBehavior{Behavior: table.BehaviorENDX, Algorithm: uint8(algo)}},
			},
		}

		if link != nil {
			link(l)
		}

		owner.Links = []*table.LsLink{l}

		return topology{owner: owner, neighbor: neighbor, network: map[string]*table.LsNode{"W": owner, "N": neighbor}}
	}

	tests := []struct {
		name           string
		topo           topology
		sid            string
		p              profile
		wantNeighbor   bool
		wantErr        string
		wantTopoReason string
	}{
		{
			name: "an unadvertised SID is used without checks",
			topo: build(0, nil, nil),
			sid:  "2001:db8:1:ff::",
			p:    flexProfile,
		},
		{
			name: "an advertised SID of the plane's algorithm ends at its node",
			topo: build(128, nil, nil),
			sid:  nodeSID,
			p:    flexProfile,
		},
		{
			name:    "an advertised SID of another algorithm is rejected",
			topo:    build(0, nil, nil),
			sid:     nodeSID,
			p:       flexProfile,
			wantErr: "explicit SID 2001:db8:1:: is advertised for algorithm 0, not 128",
		},
		{
			name:         "an End.X SID ends at its neighbor",
			topo:         build(128, []table.Algorithm{128}, nil),
			sid:          endXSID,
			p:            flexProfile,
			wantNeighbor: true,
		},
		{
			name:    "an End.X SID over a link excluded by the FAD is rejected",
			topo:    build(128, []table.Algorithm{128}, func(l *table.LsLink) { l.ASLA = []*table.ASLA{{Attributes: table.LinkAttributes{SRLGs: []uint32{7}}}} }),
			sid:     endXSID,
			p:       flexProfile,
			wantErr: "explicit End.X SID 2001:db8:1:e:: uses a link outside the plane's topology",
		},
		{
			name: "an End.X SID over a link outside the plane's family is rejected",
			topo: build(0, nil, func(l *table.LsLink) {
				l.Local.IPv6, l.Remote.IPv6 = netip.Addr{}, netip.Addr{}
				l.Local.IPv4, l.Remote.IPv4 = cspfInternalTestLocalIPv4, cspfInternalTestRemoteIPv4
			}),
			sid:     endXSID,
			p:       defaultProfile,
			wantErr: "explicit End.X SID 2001:db8:1:e:: uses a link outside the plane's topology",
		},
		{
			name: "an End.X SID whose neighbor is missing from the TED is a topology limitation",
			topo: func() topology {
				topo := build(0, nil, nil)
				delete(topo.network, "N")

				return topo
			}(),
			sid:            endXSID,
			p:              defaultProfile,
			wantErr:        "neighbor N of explicit End.X SID 2001:db8:1:e:: not found in TED",
			wantTopoReason: reasonTEDDataIncomplete,
		},
		{
			name:    "an End.X SID whose neighbor does not participate in the algorithm is rejected",
			topo:    build(128, nil, nil),
			sid:     endXSID,
			p:       flexProfile,
			wantErr: "neighbor N of explicit End.X SID 2001:db8:1:e:: does not participate in algorithm 128",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			sid := table.SRv6SID(netip.MustParseAddr(tt.sid))
			got, egress, err := resolveExplicitSRv6SID(tt.topo.owner, sid, tt.p, tt.topo.network)

			if tt.wantErr != "" {
				require.EqualError(t, err, tt.wantErr)

				if tt.wantTopoReason != "" {
					var topoErr *TopologyLimitationError
					require.ErrorAs(t, err, &topoErr)
					assert.Equal(t, tt.wantTopoReason, topoErr.Reason)
				} else {
					var inputErr *InvalidInputError
					require.ErrorAs(t, err, &inputErr)
				}

				return
			}

			require.NoError(t, err)
			assert.Equal(t, tt.topo.owner.LookupSRv6SID(sid).Segment, got)

			wantEgress := tt.topo.owner
			if tt.wantNeighbor {
				wantEgress = tt.topo.neighbor
			}

			assert.Same(t, wantEgress, egress)
		})
	}
}

func TestResolveExplicitSRMPLSLabel(t *testing.T) {
	t.Parallel()

	const (
		srgbBegin = 16000
		adjLabel  = 24001
	)

	flexPlane := table.Plane{Family: table.AFIPv4, DataPlane: table.DPSRMPLS, Algorithm: 128}
	flexProfile := profile{plane: flexPlane, metric: table.IGPMetric, fad: &table.FlexAlgoDefinition{Algorithm: 128}}
	defaultProfile := profile{plane: cspfInternalTestPlaneV4SRMPLS, metric: table.IGPMetric}

	type topology struct {
		owner, neighbor *table.LsNode
		network         map[string]*table.LsNode
	}

	prefix := func(addr string, index uint32, algo table.Algorithm) *table.LsPrefix {
		return &table.LsPrefix{Prefix: netip.MustParsePrefix(addr), SIDs: []table.PrefixSID{{Index: index, Algorithm: algo}}}
	}

	build := func(adj table.AdjSID, neighborPrefixes []*table.LsPrefix, neighborAlgos []table.Algorithm) topology {
		owner := &table.LsNode{
			RouterID:     "W",
			SrgbBegin:    srgbBegin,
			SrgbEnd:      srgbBegin + 8000,
			SRAlgorithms: []table.Algorithm{128},
			Prefixes:     []*table.LsPrefix{prefix("192.0.2.1/32", 1, 0)},
		}
		neighbor := &table.LsNode{RouterID: "N", SrgbBegin: srgbBegin, Prefixes: neighborPrefixes, SRAlgorithms: neighborAlgos}
		owner.Links = []*table.LsLink{{
			Local:   table.LinkEndpoint{Node: owner, IPv4: cspfInternalTestLocalIPv4},
			Remote:  table.LinkEndpoint{Node: neighbor, IPv4: cspfInternalTestRemoteIPv4},
			Metrics: []*table.Metric{table.NewMetric(table.IGPMetric, 1)},
			AdjSids: []table.AdjSID{adj},
		}}

		return topology{owner: owner, neighbor: neighbor, network: map[string]*table.LsNode{"W": owner, "N": neighbor}}
	}
	adjV4 := table.AdjSID{Family: table.AFIPv4, Sid: adjLabel}

	tests := []struct {
		name           string
		topo           topology
		label          uint32
		p              profile
		wantNeighbor   bool
		wantErr        string
		wantTopoReason string
	}{
		{
			name:  "a label outside the SRGB that is not an Adj-SID is used without checks",
			topo:  build(adjV4, nil, nil),
			label: 30000,
			p:     flexProfile,
		},
		{
			name:  "an unadvertised Prefix-SID label is used without checks",
			topo:  build(adjV4, nil, nil),
			label: srgbBegin + 99,
			p:     flexProfile,
		},
		{
			name:  "the waypoint's own Prefix-SID ends at the waypoint",
			topo:  build(adjV4, nil, nil),
			label: srgbBegin + 1,
			p:     defaultProfile,
		},
		{
			name:         "another node's Prefix-SID ends at that node",
			topo:         build(adjV4, []*table.LsPrefix{prefix("192.0.2.2/32", 2, 0)}, nil),
			label:        srgbBegin + 2,
			p:            defaultProfile,
			wantNeighbor: true,
		},
		{
			name:    "a Prefix-SID of another algorithm is rejected",
			topo:    build(adjV4, []*table.LsPrefix{prefix("192.0.2.2/32", 2, 0)}, []table.Algorithm{128}),
			label:   srgbBegin + 2,
			p:       flexProfile,
			wantErr: "explicit label 16002 is a Prefix-SID of N outside algorithm 128 for ipv4",
		},
		{
			name:    "a Prefix-SID of another family is rejected",
			topo:    build(adjV4, []*table.LsPrefix{prefix("2001:db8::2/128", 2, 0)}, nil),
			label:   srgbBegin + 2,
			p:       defaultProfile,
			wantErr: "explicit label 16002 is a Prefix-SID of N outside algorithm 0 for ipv4",
		},
		{
			name:    "a Prefix-SID owner that does not participate in the algorithm is rejected",
			topo:    build(adjV4, []*table.LsPrefix{prefix("192.0.2.2/32", 2, 128)}, nil),
			label:   srgbBegin + 2,
			p:       flexProfile,
			wantErr: "owner N of explicit label 16002 does not participate in algorithm 128",
		},
		{
			name:           "a Prefix-SID index advertised by two nodes is a topology limitation",
			topo:           build(adjV4, []*table.LsPrefix{prefix("192.0.2.2/32", 1, 0)}, nil),
			label:          srgbBegin + 1,
			p:              defaultProfile,
			wantErr:        "explicit label 16001 is the Prefix-SID of both N and W",
			wantTopoReason: reasonTEDDataIncomplete,
		},
		{
			name:         "an Adj-SID ends at its neighbor",
			topo:         build(adjV4, nil, []table.Algorithm{128}),
			label:        adjLabel,
			p:            flexProfile,
			wantNeighbor: true,
		},
		{
			name:         "an Adj-SID of an unspecified family is accepted",
			topo:         build(table.AdjSID{Sid: adjLabel}, nil, nil),
			label:        adjLabel,
			p:            defaultProfile,
			wantNeighbor: true,
		},
		{
			name:    "an Adj-SID of another family is rejected",
			topo:    build(table.AdjSID{Family: table.AFIPv6, Sid: adjLabel}, nil, nil),
			label:   adjLabel,
			p:       defaultProfile,
			wantErr: "explicit Adj-SID 24001 is advertised for ipv6, not ipv4",
		},
		{
			name:    "an Adj-SID over a link outside the plane's family is rejected",
			topo:    build(table.AdjSID{Sid: adjLabel}, nil, nil),
			label:   adjLabel,
			p:       profile{plane: cspfInternalTestPlaneV6SRMPLS, metric: table.IGPMetric},
			wantErr: "explicit Adj-SID 24001 uses a link outside the plane's topology",
		},
		{
			name:    "an Adj-SID whose neighbor does not participate in the algorithm is rejected",
			topo:    build(adjV4, nil, nil),
			label:   adjLabel,
			p:       flexProfile,
			wantErr: "neighbor N of explicit Adj-SID 24001 does not participate in algorithm 128",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, egress, err := resolveExplicitSRMPLSLabel(tt.topo.owner, tt.label, tt.p, tt.topo.network)

			if tt.wantErr != "" {
				require.EqualError(t, err, tt.wantErr)

				if tt.wantTopoReason != "" {
					var topoErr *TopologyLimitationError
					require.ErrorAs(t, err, &topoErr)
					assert.Equal(t, tt.wantTopoReason, topoErr.Reason)
				} else {
					var inputErr *InvalidInputError
					require.ErrorAs(t, err, &inputErr)
				}

				return
			}

			require.NoError(t, err)
			assert.Equal(t, table.NewSegmentSRMPLS(tt.label), got)

			wantEgress := tt.topo.owner
			if tt.wantNeighbor {
				wantEgress = tt.topo.neighbor
			}

			assert.Same(t, wantEgress, egress)
		})
	}
}

func TestPrefixSIDOwner_SkipsNilNodes(t *testing.T) {
	t.Parallel()

	owner := cspfInternalTestSRMPLSNode("A", 5)
	network := map[string]*table.LsNode{"NIL": nil, "A": owner}

	got, err := prefixSIDOwner(network, 5, 16005, cspfInternalTestPlaneV4SRMPLS)
	require.NoError(t, err)
	assert.Same(t, owner, got)
}

func TestAdjacencyNeighbor_UnknownRemoteNode(t *testing.T) {
	t.Parallel()

	a := cspfInternalTestNodeWithoutSID("A")
	link := &table.LsLink{Local: table.LinkEndpoint{Node: a}}
	p := profile{plane: cspfInternalTestPlaneV4SRMPLS}

	_, err := adjacencyNeighbor(a, link, "End.X SID 2001:db8::1", p, map[string]*table.LsNode{"A": a})
	require.ErrorContains(t, err, "neighbor of explicit End.X SID 2001:db8::1 is unknown")

	var topoLimit *TopologyLimitationError
	require.ErrorAs(t, err, &topoLimit)
	assert.Equal(t, reasonTEDDataIncomplete, topoLimit.Reason)
}
