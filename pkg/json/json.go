package json_pkg

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"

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

func PrintJson(dirName, fileName string, row any) error {
	dirName = strings.ReplaceAll(dirName, "ethereum/", "")
	dirName = strings.ReplaceAll(dirName, "/", "_")

	err := os.MkdirAll(fmt.Sprintf("./json/%s", dirName), 0755)
	if err != nil && !errors.Is(err, os.ErrExist) {
		log.Error().Err(err).Msg("PrintJson: Mkdir")
		return err
	}

	data, err := json.MarshalIndent(row, "", "  ")
	if err != nil {
		log.Error().Err(err).Msg("PrintJson: MarshalIndent")
		return err
	}

	err = os.WriteFile(fmt.Sprintf("./json/%s/%s.json", dirName, fileName), data, 0644)
	if err != nil {
		log.Error().Err(err).Msg("PrintJson: WriteFile")
		return err
	}
	return nil
}
