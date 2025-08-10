# AWS Bedrock Chat Lambda

A serverless chat application built with Go that uses AWS Bedrock Agents for AI conversations and DynamoDB for session persistence. Deployed as a Lambda function with Function URLs for direct HTTP access.

## Features

- **AI-Powered Chat** - Integrates with AWS Bedrock Agents for intelligent conversations
- **Session Management** - Persistent chat sessions stored in DynamoDB with automatic cleanup
- **Serverless** - Runs on AWS Lambda with Function URLs (no API Gateway needed)
- **Secure Sessions** - HttpOnly cookies with session isolation per user
- **Responsive UI** - Clean, mobile-friendly chat interface
- **Production Ready** - Error handling, logging, and proper security headers

## Architecture

```
User Browser ←→ Lambda Function URL ←→ Lambda Function ←→ Bedrock Agent
                                            ↓
                                      DynamoDB Sessions
```

## Prerequisites

- AWS CLI configured with appropriate permissions
- Go 1.21 or later
- AWS Bedrock Agent created and accessible
- Permissions for Lambda, DynamoDB, IAM, and Bedrock services

## Quick Start

### Set Environment Variables

```bash
export BEDROCK_AGENT_ID=YOUR_AGENT_ID
export BEDROCK_AGENT_ALIAS_ID=TSTALIASID  # Optional, defaults to TSTALIASID
export AWS_DEFAULT_REGION=us-east-1       # Optional, defaults to us-east-1
```

### Access Your Chat App

After deployment, you'll get a Function URL like:
```
https://abc123.lambda-url.us-east-1.on.aws/
```

## Manual Deployment

# Build and deploy code
GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build -ldflags="-s -w" -o bootstrap main.go
zip lambda-deployment.zip bootstrap
aws lambda update-function-code \
  --function-name bedrockchatlambda \
  --zip-file fileb://lambda-deployment.zip
```

## Required AWS Permissions

Your AWS credentials need these permissions:

```json
{
  "Version": "2012-10-17",
  "Statement": [
    {
      "Effect": "Allow",
      "Action": [
        "cloudformation:*",
        "iam:CreateRole",
        "iam:PutRolePolicy",
        "iam:PassRole",
        "lambda:*",
        "dynamodb:CreateTable",
        "bedrock:InvokeAgent",
        "bedrock-agent-runtime:InvokeAgent"
      ],
      "Resource": "*"
    }
  ]
}
```

## Configuration

### Environment Variables

| Variable | Description | Default |
|----------|-------------|---------|
| `BEDROCK_AGENT_ID` | Your Bedrock Agent ID (required) | None |
| `BEDROCK_AGENT_ALIAS_ID` | Agent alias ID | `TSTALIASID` |
| `DYNAMODB_TABLE_NAME` | DynamoDB table for sessions | `bedrock-chat-sessions` |

### API Endpoints

| Method | Path | Description |
|--------|------|-------------|
| `GET` | `/` | Chat interface |
| `POST` | `/send` | Send message |
| `POST` | `/clear` | Clear session |
| `GET` | `/status` | Health check |

## Customization

### Modify the UI

Edit the `templates/chat.html` file to customize the chat interface.

### Adjust Lambda Settings

- Memory size (128MB - 10GB)
- Timeout (15s - 15min)
- Environment variables

### Session TTL

Sessions automatically expire after 7 days. To change this, modify the TTL calculation in `saveSessionToDynamoDB()`:

```go
session.TTL = time.Now().Add(7 * 24 * time.Hour).Unix() // Change 7 days
```

## Monitoring

### CloudWatch Logs

View logs in AWS CloudWatch under `/aws/lambda/bedrockchatlambda`

### Metrics

Monitor via CloudWatch metrics:
- Lambda invocations and errors
- DynamoDB read/write capacity
- Function URL response times

## Troubleshooting

### Common Issues

**Empty messages:** Lambda Function URLs base64-encode form data. This is handled automatically in the code.

**Bedrock errors:** Ensure your agent ID is correct and your AWS credentials have Bedrock permissions.

**Session issues:** Check DynamoDB table exists and Lambda has proper permissions. Make sure Lamdba timeout is set to 30 seconds or longer.

**CORS errors:** Function URL CORS is configured automatically. Check browser developer tools for specific errors.

## License

MIT License - see LICENSE file for details

