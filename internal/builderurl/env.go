package builderurl

import (
	"fmt"
	"os"
)

type envDefaults struct {
	sslMode  string
	password string
}

func readEnv() (envDefaults, error) {
	for _, name := range [...]string{
		"PGPASSFILE", "PGAPPNAME", "PGCONNECT_TIMEOUT", "PGSSLKEY", "PGSSLCERT", "PGSSLSNI", "PGSSLROOTCERT",
		"PGSSLPASSWORD", "PGSSLNEGOTIATION", "PGTARGETSESSIONATTRS", "PGSERVICE", "PGSERVICEFILE", "PGTZ",
		"PGOPTIONS", "PGMINPROTOCOLVERSION", "PGMAXPROTOCOLVERSION", "PGCHANNELBINDING", "PGREQUIREAUTH",
	} {
		if os.Getenv(name) != "" {
			return envDefaults{}, fmt.Errorf("builder connection refuses environment setting %s", name)
		}
	}
	if _, present := os.LookupEnv("PGSSLCERTMODE"); present {
		return envDefaults{}, fmt.Errorf("builder connection refuses environment setting PGSSLCERTMODE")
	}
	return envDefaults{sslMode: os.Getenv("PGSSLMODE"), password: os.Getenv("PGPASSWORD")}, nil
}
