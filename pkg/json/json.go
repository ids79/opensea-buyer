package json_pkg

import (
	"encoding/json"
	"fmt"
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

func PrintJson(row any) {
	data, err := json.MarshalIndent(row, "", "  ")
	if err != nil {
		fmt.Println(row)
	}

	fmt.Println(string(data))
}
