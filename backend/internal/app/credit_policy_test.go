package app

import (
	"encoding/json"
	"testing"

	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

func TestCreditPolicyDefaultsDoNotGrantRewards(t *testing.T) {
	db := newBulkUserTestDB(t)
	svc := &Service{repo: repository.New(db)}
	policy, err := svc.creditPolicy()
	if err != nil {
		t.Fatal(err)
	}
	if policy.DefaultMultiplierBPS != 10_000 {
		t.Fatalf("default policy = %+v", policy)
	}
	encoded, err := json.Marshal(policy)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]any
	if err := json.Unmarshal(encoded, &fields); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"signupBonusMicrocredits", "checkinBonusMicrocredits"} {
		if _, exists := fields[key]; exists {
			t.Errorf("unexpected reward field %s", key)
		}
	}
}

func TestCreditPolicyMultipliersReachOtherInstances(t *testing.T) {
	db := newBulkUserTestDB(t)
	writer := &Service{repo: repository.New(db)}
	reader := &Service{repo: repository.New(db)}
	admin := &model.User{ID: "admin", Role: model.UserRoleAdmin}
	policy := defaultCreditPolicy()
	for _, multiplier := range []int64{12_000, 10_000} {
		policy.DefaultMultiplierBPS = multiplier
		policy.ModelMultiplierBPS["model"] = multiplier + 500
		if _, err := writer.UpdateCreditPolicy(admin, policy); err != nil {
			t.Fatal(err)
		}
		got, err := reader.creditPolicy()
		if err != nil || got.DefaultMultiplierBPS != multiplier || got.ModelMultiplierBPS["model"] != multiplier+500 {
			t.Fatalf("stored policy = %+v, err = %v", got, err)
		}
	}
}

func TestCreditPolicyDeletedSettingResetsMultiplier(t *testing.T) {
	db := newBulkUserTestDB(t)
	svc := &Service{repo: repository.New(db)}
	policy := defaultCreditPolicy()
	policy.DefaultMultiplierBPS = 12_000
	encoded, err := json.Marshal(policy)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.SystemSetting{Key: creditPolicySettingKey, ValueJSON: string(encoded)}).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := svc.creditPolicy(); err != nil {
		t.Fatal(err)
	}
	if err := svc.repo.DeleteSystemSetting(creditPolicySettingKey); err != nil {
		t.Fatal(err)
	}
	if got, err := svc.creditPolicy(); err != nil || got.DefaultMultiplierBPS != 10_000 {
		t.Fatalf("policy after deleting setting = %+v, err = %v", got, err)
	}
	var count int64
	if err := db.Model(&model.CreditLedgerEntry{}).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("reward entries after deleting policy = %d, want 0", count)
	}
}

func TestCreditPolicyInvalidConfigurationDoesNotGrantRewards(t *testing.T) {
	for _, value := range []string{`{`, `{"signupBonusMicrocredits":100000000,"defaultMultiplierBasisPoints":0}`} {
		t.Run(value, func(t *testing.T) {
			db := newBulkUserTestDB(t)
			svc := &Service{repo: repository.New(db)}
			if err := db.Create(&model.SystemSetting{Key: creditPolicySettingKey, ValueJSON: value}).Error; err != nil {
				t.Fatal(err)
			}
			if _, err := svc.creditPolicy(); err == nil {
				t.Fatal("invalid reward policy did not fail")
			}
			var count int64
			if err := db.Model(&model.CreditLedgerEntry{}).Count(&count).Error; err != nil {
				t.Fatal(err)
			}
			if count != 0 {
				t.Fatalf("invalid policy created %d entries", count)
			}
		})
	}
}
