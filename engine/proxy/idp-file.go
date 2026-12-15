package proxy

import (
	"fmt"
	"io"
	"os"

	"github.com/Chemotion/chemOrc/core"
)

// ErrIdpTooLarge is the refusal of a file that can't be the metadata of one
// IdP: a federation's file is far larger.
var ErrIdpTooLarge = fmt.Errorf("%w: this file is too large for the metadata of one IdP. Ask for the metadata of your institution's IdP alone, not of the whole federation", ErrIdpMetadata)

// ReadIdpMetadataFile reads a file with IdP metadata of this machine, up to
// the size of one IdP's metadata; a larger one is refused before it is read.
func ReadIdpMetadataFile(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("%w: the file can't be read (%w)", ErrIdpMetadata, err)
	}
	defer f.Close()
	content, err := io.ReadAll(io.LimitReader(f, core.IdpMetadataMaxBytes+1))
	if err != nil {
		return nil, fmt.Errorf("%w: the file can't be read (%w)", ErrIdpMetadata, err)
	}
	if len(content) > core.IdpMetadataMaxBytes {
		return nil, ErrIdpTooLarge
	}
	return content, nil
}
