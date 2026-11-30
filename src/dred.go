package opus

import "sync"

// DRED is a deep-redundancy (DRED) payload, a small amount of extra
// information from past audio that helps the decoder conceal losses of the
// current packet. Ported from src/opus_dred_decoder related sources in the C
// reference; the DNN implementation lands in M5.
type DRED struct {
	// DNN-blob-backed state is attached in M5.
}

// DREDDecoder parses and processes DRED payloads. Ported from
// opus_dred_decoder_create / opus_dred_parse / opus_dred_process; the
// implementation lands in M5.
type DREDDecoder struct {
	mu     sync.Mutex
	closed bool
}

// NewDREDDecoder creates a DRED decoder.
func NewDREDDecoder() (*DREDDecoder, error) {
	return &DREDDecoder{}, nil
}

// Close releases the DRED decoder. It is idempotent.
func (dd *DREDDecoder) Close() error {
	dd.mu.Lock()
	defer dd.mu.Unlock()
	dd.closed = true
	return nil
}

// Parse parses a DRED payload from data, returning the DRED structure and
// the number of bytes consumed. maxDREDSamples is the maximum number of
// samples the DRED payload may represent, and samplingRate the stream rate.
func (dd *DREDDecoder) Parse(data []byte, maxDREDSamples, samplingRate int) (*DRED, int, error) {
	dd.mu.Lock()
	defer dd.mu.Unlock()
	if dd.closed {
		return nil, 0, ErrInvalidState
	}
	if len(data) < 1 {
		return nil, 0, ErrInvalidPacket
	}
	return nil, 0, ErrUnimplemented
}

// Process transforms a parsed DRED payload, returning a new DRED suitable
// for decoding with a given distance from the current frame.
func (dd *DREDDecoder) Process(src *DRED) (*DRED, error) {
	dd.mu.Lock()
	defer dd.mu.Unlock()
	if dd.closed {
		return nil, ErrInvalidState
	}
	if src == nil {
		return nil, ErrBadArg
	}
	return nil, ErrUnimplemented
}

// DREDDecode decodes a DRED payload into 16-bit PCM using the decoder's
// state (M5).
func (d *Decoder) DREDDecode(dred *DRED, dredOffset int) ([]int16, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if err := d.checkOpen(); err != nil {
		return nil, err
	}
	if dred == nil {
		return nil, ErrBadArg
	}
	return nil, ErrUnimplemented
}

// DREDDecodeFloat decodes a DRED payload into float PCM (M5).
func (d *Decoder) DREDDecodeFloat(dred *DRED, dredOffset int) ([]float32, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if err := d.checkOpen(); err != nil {
		return nil, err
	}
	if dred == nil {
		return nil, ErrBadArg
	}
	return nil, ErrUnimplemented
}
