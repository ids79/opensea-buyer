package json_pkg

import (
	"encoding/json"
	"fmt"
	"os"

	"github.com/rs/zerolog/log"
)

type FlexString string

func (f *FlexString) UnmarshalJSON(b []byte) error {
	if len(b) == 0 {
		return nil
	}

	if b[0] == '"' {
		var s string

		err := json.Unmarshal(b, &s)
		if err != nil {
			return err
		}

		*f = FlexString(s)

		return nil
	}

	*f = FlexString(string(b))

	return nil
}

func PrintJson(name string, row any) {
	data, err := json.MarshalIndent(row, "", "  ")
	if err != nil {
		log.Error().Err(err).Msg("MarshalIndent")
	}
	err = os.WriteFile(fmt.Sprintf("./json/%s.json", name), data, 0644)
	if err != nil {
		log.Error().Err(err).Msg("WriteFile")
	}
}
