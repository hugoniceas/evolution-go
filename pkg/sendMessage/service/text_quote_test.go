package send_service

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/evolution-foundation/evolution-go/pkg/config"
	instance_model "github.com/evolution-foundation/evolution-go/pkg/instance/model"
	logger_wrapper "github.com/evolution-foundation/evolution-go/pkg/logger"
	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/store"
	"google.golang.org/protobuf/encoding/prototext"
	"google.golang.org/protobuf/proto"
)

func TestSendTextQuoteContext(t *testing.T) {
	const (
		destination = "120363000000001@g.us"
		source      = "120363000000002@g.us"
		messageID   = "3EB0FAED5F6492D35F7A7B"
		participant = "123456789:3@lid"
		original    = "First line\nOriginal text with ç"
		baseQuote   = `"messageId":"` + messageID + `","participant":"` + participant + `"`
	)

	instance := &instance_model.Instance{Id: "test"}
	cfg := &config.Config{LogDirectory: t.TempDir()}
	svc := &sendService{
		clientPointer: map[string]*whatsmeow.Client{
			instance.Id: whatsmeow.NewClient(&store.Device{}, nil),
		},
		config:        cfg,
		loggerWrapper: logger_wrapper.NewLoggerManager(cfg),
	}
	t.Cleanup(func() { _ = svc.loggerWrapper.GetLogger(instance.Id).Close() })

	tests := []struct {
		name          string
		payloadFields string
		hasQuote      bool
		wantText      string
		wantRemoteJID *string
		forwarded     bool
	}{
		{
			name:          "different source group with mentions and forwarding",
			payloadFields: `,"quoted":{` + baseQuote + `,"remoteJid":"` + source + `","text":"First line\nOriginal text with ç"},"forwardingScore":2,"mentionedJid":["` + participant + `"]`,
			hasQuote:      true,
			wantText:      original,
			wantRemoteJID: proto.String(source),
			forwarded:     true,
		},
		{
			name:          "legacy quote",
			payloadFields: `,"quoted":{` + baseQuote + `}`,
			hasQuote:      true,
		},
		{
			name:          "same chat with only the original text",
			payloadFields: `,"quoted":{` + baseQuote + `,"text":"First line\nOriginal text with ç"}`,
			hasQuote:      true,
			wantText:      original,
		},
		{
			name:          "explicit same source and destination",
			payloadFields: `,"quoted":{` + baseQuote + `,"remoteJid":"` + destination + `"}`,
			hasQuote:      true,
		},
		{
			name:          "source group without original text",
			payloadFields: `,"quoted":{` + baseQuote + `,"remoteJid":"` + source + `"}`,
			hasQuote:      true,
			wantRemoteJID: proto.String(source),
		},
		{
			name:          "quote fields without a message ID",
			payloadFields: `,"quoted":{"participant":"` + participant + `","remoteJid":"` + source + `","text":"Ignored"}`,
		},
		{name: "unquoted send"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			payload := `{"number":"` + destination + `","text":"Reply","id":"reply-id"` + tt.payloadFields + `}`
			var request TextStruct
			if err := json.Unmarshal([]byte(payload), &request); err != nil {
				t.Fatal(err)
			}
			msg := &waE2E.Message{ExtendedTextMessage: &waE2E.ExtendedTextMessage{Text: &request.Text}}
			data := request.sendData()
			if data.Number != destination {
				t.Fatalf("destination = %q, want %q", data.Number, destination)
			}

			// A client without an account stops at transport before contacting WhatsApp.
			_, err := svc.SendMessage(instance, msg, "ExtendedTextMessage", data)
			if !errors.Is(err, whatsmeow.ErrNotLoggedIn) {
				t.Fatalf("expected transport to stop with ErrNotLoggedIn, got %v", err)
			}
			if msg.GetExtendedTextMessage().GetText() != "Reply" {
				t.Fatalf("reply text changed: %q", msg.GetExtendedTextMessage().GetText())
			}

			want := &waE2E.ContextInfo{}
			if tt.hasQuote {
				want.StanzaID = proto.String(messageID)
				want.Participant = proto.String(participant)
				want.RemoteJID = tt.wantRemoteJID
				want.QuotedMessage = &waE2E.Message{Conversation: proto.String(tt.wantText)}
			}
			if tt.forwarded {
				want.ForwardingScore = proto.Uint32(2)
				want.IsForwarded = proto.Bool(true)
				want.MentionedJID = []string{participant}
			}
			if got := msg.GetExtendedTextMessage().GetContextInfo(); !proto.Equal(got, want) {
				t.Errorf("context = %s, want %s", prototext.Format(got), prototext.Format(want))
			}
		})
	}
}
