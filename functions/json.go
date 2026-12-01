package functions

import (
	"encoding/json"
	"io"
	"os"
)

func JsonReader(FileName string, TypeS any) bool {
	jsonFile, _ := os.Open(FileName)
	defer jsonFile.Close()
	byteValue, _ := io.ReadAll(jsonFile)
	err := json.Unmarshal(byteValue, &TypeS)
	if err != nil {
		return false
	}
	return true
}
func JsonWriter(FileName string, TypeS any) bool {
	jsonFile, _ := os.Open(FileName)
	defer jsonFile.Close()
	jsonData, _ := json.MarshalIndent(TypeS, "", "\t")
	err := os.WriteFile(FileName, jsonData, 0777)
	if err != nil {
		return false
	}
	return true
}
