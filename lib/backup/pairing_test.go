// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package backup

import (
	"testing"
	"time"

	"github.com/syncthing/syncthing/lib/protocol"
)

func TestPairingManagerGenerateVerifyAndExpiry(t *testing.T) {
	devID := protocol.DeviceID{1, 2, 3, 4}
	peerID := protocol.DeviceID{9, 8, 7, 6}
	mgr := NewPairingManager()
	t0 := time.Date(2026, 12, 7, 11, 0, 0, 0, time.UTC)

	st, err := mgr.GeneratePIN(devID, "Office-PC", []string{"accounting"}, t0)
	if err != nil {
		t.Fatalf("GeneratePIN failed: %v", err)
	}
	if len(st.PIN) != 6 || !st.Active {
		t.Fatalf("unexpected PIN status: %+v", st)
	}
	beacon, ok := mgr.ActiveBeacon(t0)
	if !ok {
		t.Fatal("expected active beacon")
	}
	if beacon.PINHash == "" || beacon.Nonce == "" || beacon.PINHash == st.PIN {
		t.Fatalf("beacon must expose salted hash+nonce, never raw PIN: %+v", beacon)
	}
	if !MatchesPairPINHash(st.PIN, beacon.Nonce, beacon.PINHash) {
		t.Fatal("MatchesPairPINHash should match generated PIN")
	}
	if MatchesPairPINHash("000000", beacon.Nonce, beacon.PINHash) && st.PIN != "000000" {
		t.Fatal("MatchesPairPINHash should reject wrong PIN")
	}

	// Expired PIN fails.
	proof := ComputePairChallengeProof(st.PIN, beacon.Nonce, devID.String(), peerID.String())
	if _, err := mgr.VerifyProof(beacon.Nonce, proof, peerID.String(), t0.Add(PairPINTTL+time.Second)); err == nil {
		t.Fatal("expected expired PIN verification to fail")
	}

	// Valid PIN succeeds once and is consumed (single-use).
	st2, err := mgr.GeneratePIN(devID, "Office-PC", []string{"accounting"}, t0)
	if err != nil {
		t.Fatal(err)
	}
	b2, _ := mgr.ActiveBeacon(t0)
	proof2 := ComputePairChallengeProof(st2.PIN, b2.Nonce, devID.String(), peerID.String())
	outcome, err := mgr.VerifyProof(b2.Nonce, proof2, peerID.String(), t0.Add(30*time.Second))
	if err != nil {
		t.Fatalf("expected valid proof to succeed: %v", err)
	}
	if len(outcome.BundleIDs) != 1 || outcome.BundleIDs[0] != "accounting" {
		t.Fatalf("unexpected outcome bundles: %+v", outcome)
	}
	if _, ok := mgr.ActiveBeacon(t0.Add(31 * time.Second)); ok {
		t.Fatal("expected single-use PIN to be consumed after successful verification")
	}
}

func TestPairingManagerLocksAfterFiveFailedAttempts(t *testing.T) {
	devID := protocol.DeviceID{1, 2, 3, 4}
	peerID := protocol.DeviceID{5, 6, 7, 8}
	mgr := NewPairingManager()
	t0 := time.Date(2026, 12, 7, 11, 0, 0, 0, time.UTC)

	st, err := mgr.GeneratePIN(devID, "Server", nil, t0)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := mgr.ActiveBeacon(t0)

	for i := 0; i < MaxPairAttempts; i++ {
		if _, err := mgr.VerifyProof(b.Nonce, "deadbeef", peerID.String(), t0.Add(time.Duration(i)*time.Second)); err == nil {
			t.Fatalf("attempt %d should fail", i+1)
		}
	}

	// After 5 failures, even the real proof MUST be rejected!
	realProof := ComputePairChallengeProof(st.PIN, b.Nonce, devID.String(), peerID.String())
	if _, err := mgr.VerifyProof(b.Nonce, realProof, peerID.String(), t0.Add(10*time.Second)); err == nil {
		t.Fatal("expected PIN to be revoked after 5 failed attempts")
	}
	if _, ok := mgr.ActiveBeacon(t0.Add(11 * time.Second)); ok {
		t.Fatal("revoked PIN must not advertise beacon")
	}
}
