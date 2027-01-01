// Package queue is the one queue every postcard goes through.
package queue

import (
	"context"
	"strconv"
	"sync"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/sqs"
	"github.com/aws/aws-sdk-go-v2/service/sqs/types"
)

// Message is one message, held by whoever received it until it is deleted or retried.
type Message struct {
	Body   string
	Tries  int // counting this one
	handle string
}

// Queue delivers each message at least once.
type Queue interface {
	Send(ctx context.Context, body string, delay time.Duration) error
	Receive(ctx context.Context) ([]Message, error)
	Delete(ctx context.Context, m Message) error
	Retry(ctx context.Context, m Message, after time.Duration) error
	Waiting(ctx context.Context) (int, error)
}

// SQS is the real queue.
type SQS struct {
	client *sqs.Client
	name   string
	mu     sync.Mutex
	url    string
}

// NewSQS uses the queue with this name.
func NewSQS(cfg aws.Config, name string) *SQS {
	return &SQS{client: sqs.NewFromConfig(cfg), name: name}
}

func (q *SQS) address(ctx context.Context) (*string, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.url == "" {
		found, err := q.client.GetQueueUrl(ctx, &sqs.GetQueueUrlInput{QueueName: &q.name})
		if err != nil {
			return nil, err
		}
		q.url = *found.QueueUrl
	}
	return aws.String(q.url), nil
}

func (q *SQS) Send(ctx context.Context, body string, delay time.Duration) error {
	url, err := q.address(ctx)
	if err != nil {
		return err
	}
	_, err = q.client.SendMessage(ctx, &sqs.SendMessageInput{QueueUrl: url, MessageBody: &body, DelaySeconds: int32(delay.Seconds())})
	return err
}

func (q *SQS) Receive(ctx context.Context) ([]Message, error) {
	url, err := q.address(ctx)
	if err != nil {
		return nil, err
	}
	reply, err := q.client.ReceiveMessage(ctx, &sqs.ReceiveMessageInput{
		QueueUrl: url, MaxNumberOfMessages: 6, WaitTimeSeconds: 5, VisibilityTimeout: 60,
		MessageSystemAttributeNames: []types.MessageSystemAttributeName{types.MessageSystemAttributeNameApproximateReceiveCount},
	})
	if err != nil {
		return nil, err
	}
	messages := make([]Message, 0, len(reply.Messages))
	for _, m := range reply.Messages {
		tries, _ := strconv.Atoi(m.Attributes["ApproximateReceiveCount"])
		messages = append(messages, Message{Body: aws.ToString(m.Body), Tries: max(tries, 1), handle: aws.ToString(m.ReceiptHandle)})
	}
	return messages, nil
}

func (q *SQS) Delete(ctx context.Context, m Message) error {
	url, err := q.address(ctx)
	if err != nil {
		return err
	}
	_, err = q.client.DeleteMessage(ctx, &sqs.DeleteMessageInput{QueueUrl: url, ReceiptHandle: &m.handle})
	return err
}

func (q *SQS) Retry(ctx context.Context, m Message, after time.Duration) error {
	url, err := q.address(ctx)
	if err != nil {
		return err
	}
	_, err = q.client.ChangeMessageVisibility(ctx, &sqs.ChangeMessageVisibilityInput{QueueUrl: url, ReceiptHandle: &m.handle, VisibilityTimeout: int32(after.Seconds())})
	return err
}

func (q *SQS) Waiting(ctx context.Context) (int, error) {
	url, err := q.address(ctx)
	if err != nil {
		return 0, err
	}
	reply, err := q.client.GetQueueAttributes(ctx, &sqs.GetQueueAttributesInput{QueueUrl: url, AttributeNames: []types.QueueAttributeName{
		types.QueueAttributeNameApproximateNumberOfMessages, types.QueueAttributeNameApproximateNumberOfMessagesDelayed, types.QueueAttributeNameApproximateNumberOfMessagesNotVisible}})
	if err != nil {
		return 0, err
	}
	total := 0
	for _, value := range reply.Attributes {
		n, _ := strconv.Atoi(value)
		total += n
	}
	return total, nil
}
