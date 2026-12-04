package model

import "testing"

func TestToSecretData_DefaultsTo24Hours(t *testing.T) {
	data := (&CreateSecretDataRequest{}).ToSecretData()
	if data.Duration != 24 || data.DurationType != Hour {
		t.Errorf("default lifetime = %d %s, want 24 hour", data.Duration, data.DurationType)
	}
}

func TestToSecretData_KeepsExplicitValues(t *testing.T) {
	req := &CreateSecretDataRequest{Duration: 30, DurationType: Minute, BurnAfterRead: true}
	data := req.ToSecretData()
	if data.Duration != 30 || data.DurationType != Minute || !data.BurnAfterRead {
		t.Errorf("got %+v, want 30 minute with burn_after_read", data)
	}
}
