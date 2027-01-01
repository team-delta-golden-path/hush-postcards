"""Makes what the platform's Terraform would make, in the fake AWS. Safe to run again."""

import json

import boto3

NAME = "hush-local"

sqs = boto3.client("sqs")
dead = sqs.create_queue(QueueName=f"{NAME}-dlq")["QueueUrl"]
dead_arn = sqs.get_queue_attributes(QueueUrl=dead, AttributeNames=["QueueArn"])["Attributes"]["QueueArn"]
redrive = json.dumps({"deadLetterTargetArn": dead_arn, "maxReceiveCount": 5})
sqs.create_queue(QueueName=NAME, Attributes={"RedrivePolicy": redrive})

dynamodb = boto3.client("dynamodb")
if NAME not in dynamodb.list_tables()["TableNames"]:
    dynamodb.create_table(
        TableName=NAME,
        BillingMode="PAY_PER_REQUEST",
        KeySchema=[{"AttributeName": "pk", "KeyType": "HASH"}, {"AttributeName": "sk", "KeyType": "RANGE"}],
        AttributeDefinitions=[{"AttributeName": "pk", "AttributeType": "S"}, {"AttributeName": "sk", "AttributeType": "S"}],
    )

account = boto3.client("sts").get_caller_identity()["Account"]
s3 = boto3.client("s3")
bucket = f"linkly-{NAME}-{account}"
if bucket not in [b["Name"] for b in s3.list_buckets()["Buckets"]]:
    s3.create_bucket(Bucket=bucket, CreateBucketConfiguration={"LocationConstraint": "eu-west-2"})

print("The local queue, table and bucket are ready")
