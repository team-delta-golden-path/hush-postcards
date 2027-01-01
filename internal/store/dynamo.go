package store

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/feature/dynamodb/attributevalue"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"

	"github.com/team-delta-golden-path/hush/internal/card"
)

// Dynamo keeps everything in the service's DynamoDB table:
//
//	pk            sk             what
//	CARD#<id>     CARD           a postcard
//	FEED          <time>#<no>    points to a card, newest last
//	CHARGE#<id>   CHARGE         a payment
//	STATS         TOTAL          how many cards were posted and delivered
type Dynamo struct {
	client *dynamodb.Client
	table  *string
}

func NewDynamo(cfg aws.Config, table string) *Dynamo {
	return &Dynamo{dynamodb.NewFromConfig(cfg), &table}
}

type item = map[string]types.AttributeValue

func key(pk, sk string) item {
	return item{"pk": &types.AttributeValueMemberS{Value: pk}, "sk": &types.AttributeValueMemberS{Value: sk}}
}

func cardKey(id string) item { return key("CARD#"+id, "CARD") }

func toItem(k item, value any) (item, error) {
	fields, err := attributevalue.MarshalMapWithOptions(value, func(o *attributevalue.EncoderOptions) { o.TagKey = "json" })
	if err != nil {
		return nil, err
	}
	for name, v := range k {
		fields[name] = v
	}
	return fields, nil
}

func fromItem[T any](fields item) (T, error) {
	var value T
	err := attributevalue.UnmarshalMapWithOptions(fields, &value, func(o *attributevalue.DecoderOptions) { o.TagKey = "json" })
	return value, err
}

func taken(err error) bool {
	var failed *types.ConditionalCheckFailedException
	return errors.As(err, &failed)
}

func (d *Dynamo) add(ctx context.Context, field string) (int, error) {
	reply, err := d.client.UpdateItem(ctx, &dynamodb.UpdateItemInput{
		TableName: d.table, Key: key("STATS", "TOTAL"),
		UpdateExpression:          aws.String("ADD #f :one"),
		ExpressionAttributeNames:  map[string]string{"#f": field},
		ExpressionAttributeValues: item{":one": &types.AttributeValueMemberN{Value: "1"}},
		ReturnValues:              types.ReturnValueUpdatedNew,
	})
	if err != nil {
		return 0, err
	}
	var total int
	return total, attributevalue.Unmarshal(reply.Attributes[field], &total)
}

func (d *Dynamo) Create(ctx context.Context, c card.Card) (card.Card, bool, error) {
	saved, err := d.Get(ctx, c.ID)
	created := errors.Is(err, ErrMissing)
	if err != nil && !created {
		return c, false, err
	}
	if created {
		if c.No, err = d.add(ctx, "posted"); err != nil {
			return c, false, err
		}
		fields, err := toItem(cardKey(c.ID), c)
		if err != nil {
			return c, false, err
		}
		_, err = d.client.PutItem(ctx, &dynamodb.PutItemInput{TableName: d.table, Item: fields, ConditionExpression: aws.String("attribute_not_exists(pk)")})
		if taken(err) { // the same request arrived twice at once
			created = false
			saved, err = d.Get(ctx, c.ID)
		} else {
			saved = c
		}
		if err != nil {
			return c, false, err
		}
	}
	// Written every time, in case an earlier try stopped right before this line.
	entry := key("FEED", fmt.Sprintf("%015d#%s", saved.Times[card.Posted], strconv.Itoa(saved.No)))
	entry["card"] = &types.AttributeValueMemberS{Value: saved.ID}
	_, err = d.client.PutItem(ctx, &dynamodb.PutItemInput{TableName: d.table, Item: entry})
	return saved, created, err
}

func (d *Dynamo) Get(ctx context.Context, id string) (card.Card, error) {
	reply, err := d.client.GetItem(ctx, &dynamodb.GetItemInput{TableName: d.table, Key: cardKey(id), ConsistentRead: aws.Bool(true)})
	if err != nil {
		return card.Card{}, err
	}
	if len(reply.Item) == 0 {
		return card.Card{}, ErrMissing
	}
	return fromItem[card.Card](reply.Item)
}

func (d *Dynamo) Advance(ctx context.Context, id string, from, to card.State, at int64) (card.Card, bool, error) {
	reply, err := d.client.UpdateItem(ctx, &dynamodb.UpdateItemInput{
		TableName: d.table, Key: cardKey(id),
		UpdateExpression:         aws.String("SET #state = :to, #times.#to = :at REMOVE waitingOn"),
		ConditionExpression:      aws.String("#state = :from"),
		ExpressionAttributeNames: map[string]string{"#state": "state", "#times": "times", "#to": string(to)},
		ExpressionAttributeValues: item{
			":from": &types.AttributeValueMemberS{Value: string(from)},
			":to":   &types.AttributeValueMemberS{Value: string(to)},
			":at":   &types.AttributeValueMemberN{Value: strconv.FormatInt(at, 10)},
		},
		ReturnValues: types.ReturnValueAllNew,
	})
	if taken(err) { // missing, or somebody moved it already
		current, err := d.Get(ctx, id)
		return current, false, err
	}
	if err != nil {
		return card.Card{}, false, err
	}
	if to == card.Delivered {
		if _, err := d.add(ctx, "delivered"); err != nil {
			return card.Card{}, false, err
		}
	}
	moved, err := fromItem[card.Card](reply.Attributes)
	return moved, true, err
}

func (d *Dynamo) Hold(ctx context.Context, id, service string) error {
	_, err := d.client.UpdateItem(ctx, &dynamodb.UpdateItemInput{
		TableName: d.table, Key: cardKey(id),
		UpdateExpression:          aws.String("SET waitingOn = :s"),
		ConditionExpression:       aws.String("attribute_exists(pk)"),
		ExpressionAttributeValues: item{":s": &types.AttributeValueMemberS{Value: service}},
	})
	if taken(err) {
		return ErrMissing
	}
	return err
}

func (d *Dynamo) Recent(ctx context.Context, limit int) ([]card.Card, error) {
	feed, err := d.client.Query(ctx, &dynamodb.QueryInput{
		TableName: d.table, KeyConditionExpression: aws.String("pk = :feed"),
		ExpressionAttributeValues: item{":feed": &types.AttributeValueMemberS{Value: "FEED"}},
		ScanIndexForward:          aws.Bool(false), Limit: aws.Int32(int32(limit)),
	})
	if err != nil || len(feed.Items) == 0 {
		return nil, err
	}
	keys := make([]item, len(feed.Items))
	for i, entry := range feed.Items {
		keys[i] = cardKey(entry["card"].(*types.AttributeValueMemberS).Value)
	}
	reply, err := d.client.BatchGetItem(ctx, &dynamodb.BatchGetItemInput{RequestItems: map[string]types.KeysAndAttributes{*d.table: {Keys: keys}}})
	if err != nil {
		return nil, err
	}
	var cards []card.Card
	for _, fields := range reply.Responses[*d.table] {
		c, err := fromItem[card.Card](fields)
		if err != nil {
			return nil, err
		}
		cards = append(cards, c)
	}
	slices.SortFunc(cards, func(a, b card.Card) int { return b.No - a.No })
	return cards, nil
}

func (d *Dynamo) Totals(ctx context.Context) (Totals, error) {
	reply, err := d.client.GetItem(ctx, &dynamodb.GetItemInput{TableName: d.table, Key: key("STATS", "TOTAL")})
	if err != nil {
		return Totals{}, err
	}
	return fromItem[Totals](reply.Item)
}

func (d *Dynamo) Record(ctx context.Context, c Charge) (Charge, error) {
	fields, err := toItem(key("CHARGE#"+c.Order, "CHARGE"), c)
	if err != nil {
		return c, err
	}
	_, err = d.client.PutItem(ctx, &dynamodb.PutItemInput{TableName: d.table, Item: fields, ConditionExpression: aws.String("attribute_not_exists(pk)")})
	if !taken(err) {
		return c, err
	}
	reply, err := d.client.GetItem(ctx, &dynamodb.GetItemInput{TableName: d.table, Key: key("CHARGE#"+c.Order, "CHARGE"), ConsistentRead: aws.Bool(true)})
	if err != nil {
		return c, err
	}
	return fromItem[Charge](reply.Item)
}
