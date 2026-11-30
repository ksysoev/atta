package output

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"testing"

	"github.com/stretchr/testify/assert"
)

type sampleResult struct {
	err  error
	Name string `json:"name"`
	ID   int    `json:"id"`
}

func (r sampleResult) WriteText(w io.Writer) error {
	if r.err != nil {
		return r.err
	}

	_, err := fmt.Fprintf(w, "%d %s\n", r.ID, r.Name)

	return err
}

func TestPrinterPrint(t *testing.T) {
	tests := []struct {
		result  Texter
		name    string
		want    string
		asJSON  bool
		wantErr bool
	}{
		{
			name:   "text",
			result: sampleResult{ID: 7, Name: "build"},
			want:   "7 build\n",
		},
		{
			name:   "JSON",
			result: sampleResult{ID: 7, Name: "build"},
			asJSON: true,
			want:   "{\"name\":\"build\",\"id\":7}\n",
		},
		{
			name:   "JSON keeps HTML characters",
			result: sampleResult{ID: 1, Name: "fix a&b <x>"},
			asJSON: true,
			want:   "{\"name\":\"fix a&b <x>\",\"id\":1}\n",
		},
		{
			name:    "nil result",
			result:  nil,
			wantErr: true,
		},
		{
			name:    "text write error",
			result:  sampleResult{err: errors.New("closed")},
			wantErr: true,
		},
		{
			name:    "JSON encode error",
			result:  unencodable{},
			asJSON:  true,
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer

			err := New(&buf, tt.asJSON).Print(tt.result)
			if tt.wantErr {
				assert.Error(t, err)

				return
			}

			assert.NoError(t, err)
			assert.Equal(t, tt.want, buf.String())
		})
	}
}

type unencodable struct {
	Ch chan int `json:"ch"`
}

func (unencodable) WriteText(io.Writer) error { return nil }
