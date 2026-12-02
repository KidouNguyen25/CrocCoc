package storeauth

import (
	"encoding/json"
	"errors"
)

const ExpectedPackageFamilyName = "KidouNguyen.CrocCoc_gdcah4yhjdgdw"

type Result struct {
	Channel           string `json:"channel"`
	State             string `json:"state"`
	PackageFamilyName string `json:"packageFamilyName,omitempty"`
	LicenseActive     bool   `json:"licenseActive,omitempty"`
	Trial             bool   `json:"trial,omitempty"`
}

type licenseProbe struct {
	State    string `json:"state"`
	IsActive bool   `json:"isActive"`
	IsTrial  bool   `json:"isTrial"`
}

func parseLicenseProbe(data []byte) (licenseProbe, error) {
	var result licenseProbe
	if len(data) == 0 || len(data) > 4096 {
		return result, errors.New("invalid Store license probe response size")
	}
	if err := json.Unmarshal(data, &result); err != nil {
		return result, err
	}
	if result.State != "ok" {
		return result, errors.New("Microsoft Store license is unavailable")
	}
	return result, nil
}

func resultFromLicense(family string, probe licenseProbe) Result {
	result := Result{
		Channel:           "microsoft-store",
		PackageFamilyName: family,
		LicenseActive:     probe.IsActive,
		Trial:             probe.IsTrial,
	}
	switch {
	case !probe.IsActive:
		result.State = "license_inactive"
	case probe.IsTrial:
		result.State = "trial"
	default:
		result.State = "verified"
	}
	return result
}
