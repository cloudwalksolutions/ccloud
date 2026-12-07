package cloudwalk

import (
	_ "embed"

	"github.com/cloudwalksolutions/ccloud/internal/cloud"
)

var (
	//go:embed ca/us-central1.crt
	usCentral1 []byte
	//go:embed ca/us-east1.crt
	usEast1 []byte
)

const developerDomain = "cloudwalksolutions.net"

var (
	ClientID     string
	ClientSecret string
)

func Cloud() cloud.Cloud {
	return cloud.Cloud{
		Name:         "cloudwalk",
		Issuer:       "https://accounts.google.com",
		ClientID:     ClientID,
		ClientSecret: ClientSecret,
		Scopes:       []string{"email"},
		APIServer:    "https://kubernetes.default.svc.cluster.local",
		Regions: []cloud.Region{
			region("us-central1", 16444, usCentral1),
			region("us-east1", 16443, usEast1),
		},
		RepoDir:  ".cloudwalk",
		Releases: "https://api.github.com/repos/cloudwalksolutions/ccloud/releases/latest",
		Database: cloud.Database{
			Primary:   "postgres-operator.crunchydata.com/cluster=crunchydb,postgres-operator.crunchydata.com/role=master",
			Port:      5432,
			Secret:    "crunchydb-pguser-crunchydb",
			Reset:     "db-reset",
			Backup:    "db-backup",
			Fetch:     "db-fetch",
			Restore:   "db-restore",
			Fetched:   "--repo2-path=/restore/%s/%s/crunchydb/repo2",
			Container: "database",
			Offsite:   cloud.Offsite{Namespace: "s3", CronJob: "offsite"},
		},
		Env: cloud.Env{
			Deployment:    "api-dep",
			Container:     "api",
			File:          "src/api/.env",
			SecretManager: "https://secretmanager.googleapis.com",
			Published:     []string{"^(nonprod|prod)-logto-"},
			DevSecrets:    cloud.DevSecrets{DeclaredIn: "stage", ProjectIn: "ci", Store: "gcp"},
		},
	}
}

func region(name string, port int, authority []byte) cloud.Region {
	return cloud.Region{
		Name:      name,
		Host:      "k8s." + name + "." + developerDomain,
		Port:      port,
		Authority: authority,
		Gateway:   "https://api." + name + "." + developerDomain,
	}
}
