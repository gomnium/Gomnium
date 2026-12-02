package mailer_test

import (
	"context"
	"database/sql"
	"embed"
	"fmt"
	"os"

	"github.com/gomnium/gomnium/mailer"
	"github.com/gomnium/gomnium/mailer/queue"
	queueorm "github.com/gomnium/gomnium/mailer/queue/orm"
	"github.com/gomnium/gomnium/mailer/queue/orm/migrate"
	"github.com/gomnium/gomnium/mailer/smtp"
)

func ExampleMailer_Send() {
	transport := mailer.TransportFunc(func(ctx context.Context, d mailer.Delivery) error {
		fmt.Println("accepted by test transport:", len(d.Recipients), "recipient")
		return nil
	})
	mail, err := mailer.New(mailer.Options{From: "no-reply@example.com", Transport: transport})
	if err != nil {
		panic(err)
	}
	if err = mail.Send(context.Background(), mailer.Message{To: []string{"john@example.com"}, Subject: "Welcome!", Text: "Your account is ready."}); err != nil {
		panic(err)
	}
	// Output: accepted by test transport: 1 recipient
}

//go:embed testdata/templates/*
var invoiceFS embed.FS

// sendInvoice is the compile-checked complete invoice flow. The caller supplies
// its authorized PDF bytes and chooses either immediate or queued submission.
func sendInvoice(ctx context.Context, db *sql.DB, pdf []byte, queued bool) error {
	templates, err := mailer.LoadTemplates(invoiceFS, map[string]mailer.TemplateFiles{"invoice.en": {Subject: "testdata/templates/subject.txt", Text: "testdata/templates/text.txt", HTML: "testdata/templates/body.html"}})
	if err != nil {
		return err
	}
	transport, err := smtp.New(smtp.Options{Host: "smtp.example.com", Port: 587, TLSMode: smtp.STARTTLS, Username: "application", Password: os.Getenv("SMTP_PASSWORD")})
	if err != nil {
		return err
	}
	mail, err := mailer.New(mailer.Options{From: "Billing <billing@example.com>", Transport: transport, Templates: templates})
	if err != nil {
		return err
	}
	base := mailer.Message{To: []string{"john@example.com"}, Attachments: []mailer.Attachment{{Filename: "invoice-123.pdf", ContentType: "application/pdf", Data: pdf}}}
	values := map[string]any{"Name": "John", "Number": "INV-123"}
	if !queued {
		return mail.SendTemplate(ctx, "invoice.en", base, values)
	}
	message, err := mail.RenderTemplate(ctx, "invoice.en", base, values)
	if err != nil {
		return err
	}
	store, err := queueorm.New(queueorm.Options{DB: db, Dialect: "postgres"})
	if err != nil {
		return err
	}
	outbox, err := queue.New(queue.Options{Mailer: mail, Store: store})
	if err != nil {
		return err
	}
	_, err = outbox.Enqueue(ctx, message, "invoice:INV-123:v1")
	return err
}

// Explicit deployment action, separate from Send or request construction.
func applyMailerMigrations(ctx context.Context, db *sql.DB) error {
	runner, e := migrate.New(db)
	if e != nil {
		return e
	}
	_, e = runner.Up(ctx)
	return e
}
func ExampleTemplates_Render() {
	templates, err := mailer.NewTemplates(map[string]mailer.Template{"welcome.en": {Subject: "Welcome {{.Name}}", Text: "Hello {{.Name}}", HTML: "<p>Hello {{.Name}}</p>"}})
	if err != nil {
		panic(err)
	}
	message, err := templates.Render(context.Background(), "welcome.en", mailer.Message{To: []string{"john@example.com"}}, map[string]any{"Name": "<John>"}, 4096)
	if err != nil {
		panic(err)
	}
	fmt.Println(message.Subject)
	fmt.Println(message.HTML)
	// Output:
	// Welcome <John>
	// <p>Hello &lt;John&gt;</p>
}
