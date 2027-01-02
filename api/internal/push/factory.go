package push

import (
	"github.com/labajkrystian/pet-in-vet/api/internal/config"
)

// SenderFromConfig builds the Sender for the providers that have credentials in cfg. A platform without
// credentials stays nil, so its devices are skipped (ErrNotConfigured).
func SenderFromConfig(cfg config.Config) (Sender, error) {
	var r Router
	if cfg.FCMCredentialsJSON != "" {
		f, err := NewFCM(FCMConfig{CredentialsJSON: cfg.FCMCredentialsJSON, ProjectID: cfg.FCMProjectID})
		if err != nil {
			return nil, err
		}
		r.Android = f
	}
	if cfg.APNsPrivateKey != "" {
		a, err := NewAPNs(APNsConfig{PrivateKeyPEM: cfg.APNsPrivateKey, KeyID: cfg.APNsKeyID, TeamID: cfg.APNsTeamID,
			Topic: cfg.APNsTopic, Sandbox: cfg.APNsSandbox})
		if err != nil {
			return nil, err
		}
		r.IOS = a
	}
	return r, nil
}
