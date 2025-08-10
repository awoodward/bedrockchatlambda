package main

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html/template"
	"log"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/aws/aws-lambda-go/events"
	"github.com/aws/aws-lambda-go/lambda"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/feature/dynamodb/attributevalue"
	"github.com/aws/aws-sdk-go-v2/service/bedrockagentruntime"
	"github.com/aws/aws-sdk-go-v2/service/bedrockagentruntime/types"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	dynamoTypes "github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
)

// Message represents a chat message
type Message struct {
	Content   string    `json:"content" dynamodbav:"content"`
	IsUser    bool      `json:"is_user" dynamodbav:"is_user"`
	Timestamp time.Time `json:"timestamp" dynamodbav:"timestamp"`
}

// ChatSession represents a chat session stored in DynamoDB
type ChatSession struct {
	SessionID    string    `json:"session_id" dynamodbav:"session_id"`
	Messages     []Message `json:"messages" dynamodbav:"messages"`
	BedrockID    string    `json:"bedrock_id" dynamodbav:"bedrock_id"`
	LastActivity time.Time `json:"last_activity" dynamodbav:"last_activity"`
	TTL          int64     `json:"ttl" dynamodbav:"ttl"` // DynamoDB TTL
}

// PageData holds the data for template rendering
type PageData struct {
	Messages []Message
}

var (
	bedrockAgent *bedrockagentruntime.Client
	dynamoClient *dynamodb.Client
	chatTemplate string
	tableName    string
)

func init() {
	// Get table name from environment variable
	tableName = os.Getenv("DYNAMODB_TABLE_NAME")
	if tableName == "" {
		tableName = "bedrock-chat-sessions" // Default table name
	}

	// Initialize AWS clients
	cfg, err := config.LoadDefaultConfig(context.TODO())
	if err != nil {
		log.Fatal("Error loading AWS config:", err)
	}

	bedrockAgent = bedrockagentruntime.NewFromConfig(cfg)
	dynamoClient = dynamodb.NewFromConfig(cfg)

	log.Printf("Initialized AWS clients")
	log.Printf("DynamoDB table: %s", tableName)
}

// generateSessionID creates a random session ID
func generateSessionID() string {
	bytes := make([]byte, 16)
	if _, err := rand.Read(bytes); err != nil {
		return fmt.Sprintf("session-%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(bytes)
}

// getSessionFromDynamoDB retrieves a session from DynamoDB
func getSessionFromDynamoDB(ctx context.Context, sessionID string) (*ChatSession, error) {
	result, err := dynamoClient.GetItem(ctx, &dynamodb.GetItemInput{
		TableName: aws.String(tableName),
		Key: map[string]dynamoTypes.AttributeValue{
			"session_id": &dynamoTypes.AttributeValueMemberS{Value: sessionID},
		},
	})

	if err != nil {
		return nil, fmt.Errorf("error getting session from DynamoDB: %w", err)
	}

	if result.Item == nil {
		return nil, nil // Session not found
	}

	var session ChatSession
	err = attributevalue.UnmarshalMap(result.Item, &session)
	if err != nil {
		return nil, fmt.Errorf("error unmarshaling session: %w", err)
	}

	return &session, nil
}

// saveSessionToDynamoDB saves a session to DynamoDB
func saveSessionToDynamoDB(ctx context.Context, session *ChatSession) error {
	// Set TTL to 7 days from now
	session.TTL = time.Now().Add(7 * 24 * time.Hour).Unix()
	session.LastActivity = time.Now()

	item, err := attributevalue.MarshalMap(session)
	if err != nil {
		return fmt.Errorf("error marshaling session: %w", err)
	}

	_, err = dynamoClient.PutItem(ctx, &dynamodb.PutItemInput{
		TableName: aws.String(tableName),
		Item:      item,
	})

	if err != nil {
		return fmt.Errorf("error saving session to DynamoDB: %w", err)
	}

	return nil
}

// deleteSessionFromDynamoDB removes a session from DynamoDB
func deleteSessionFromDynamoDB(ctx context.Context, sessionID string) error {
	_, err := dynamoClient.DeleteItem(ctx, &dynamodb.DeleteItemInput{
		TableName: aws.String(tableName),
		Key: map[string]dynamoTypes.AttributeValue{
			"session_id": &dynamoTypes.AttributeValueMemberS{Value: sessionID},
		},
	})

	if err != nil {
		return fmt.Errorf("error deleting session from DynamoDB: %w", err)
	}

	return nil
}

// getOrCreateSession gets an existing session or creates a new one
func getOrCreateSession(ctx context.Context, sessionID string) (*ChatSession, error) {
	if sessionID != "" {
		session, err := getSessionFromDynamoDB(ctx, sessionID)
		if err != nil {
			log.Printf("Error getting session from DynamoDB: %v", err)
		} else if session != nil {
			return session, nil
		}
	}

	// Create new session
	newSessionID := generateSessionID()
	bedrockSessionID := fmt.Sprintf("bedrock-session-%d-%s", time.Now().Unix(), newSessionID[:8])

	session := &ChatSession{
		SessionID:    newSessionID,
		Messages:     make([]Message, 0),
		BedrockID:    bedrockSessionID,
		LastActivity: time.Now(),
	}

	return session, nil
}

// callBedrockAgent sends a message to AWS Bedrock Agent
func callBedrockAgent(ctx context.Context, userMessage string, bedrockSessionID string) (string, error) {
	agentID := os.Getenv("BEDROCK_AGENT_ID")
	if agentID == "" {
		return "", fmt.Errorf("BEDROCK_AGENT_ID environment variable not set")
	}

	agentAliasID := os.Getenv("BEDROCK_AGENT_ALIAS_ID")
	if agentAliasID == "" {
		agentAliasID = "TSTALIASID"
	}

	input := &bedrockagentruntime.InvokeAgentInput{
		AgentId:      aws.String(agentID),
		AgentAliasId: aws.String(agentAliasID),
		SessionId:    aws.String(bedrockSessionID),
		InputText:    aws.String(userMessage),
	}

	result, err := bedrockAgent.InvokeAgent(ctx, input)
	if err != nil {
		return "", fmt.Errorf("error calling Bedrock Agent: %w", err)
	}

	var response strings.Builder
	eventStream := result.GetStream()
	defer eventStream.Close()

	for event := range result.GetStream().Events() {
		switch e := event.(type) {
		case *types.ResponseStreamMemberChunk:
			if e.Value.Bytes != nil {
				response.Write(e.Value.Bytes)
			}
		case *types.ResponseStreamMemberTrace:
			log.Printf("Agent trace: %+v", e.Value)
		}
	}

	if err := eventStream.Err(); err != nil {
		return "", fmt.Errorf("error reading event stream: %w", err)
	}

	responseText := response.String()
	if responseText == "" {
		return "I'm sorry, I didn't receive a response from the agent.", nil
	}

	return responseText, nil
}

// extractCookieValue extracts a cookie value from the headers
func extractCookieValue(headers map[string]string, cookieName string) string {
	cookieHeader, exists := headers["cookie"]
	if !exists {
		cookieHeader = headers["Cookie"] // Try capitalized version
	}

	if cookieHeader == "" {
		return ""
	}

	cookies := strings.Split(cookieHeader, ";")
	for _, cookie := range cookies {
		parts := strings.SplitN(strings.TrimSpace(cookie), "=", 2)
		if len(parts) == 2 && parts[0] == cookieName {
			return parts[1]
		}
	}
	return ""
}

// handleChatPage renders the chat interface
func handleChatPage(ctx context.Context, event events.LambdaFunctionURLRequest) (events.LambdaFunctionURLResponse, error) {
	sessionID := extractCookieValue(event.Headers, "session_id")

	session, err := getOrCreateSession(ctx, sessionID)
	if err != nil {
		return events.LambdaFunctionURLResponse{
			StatusCode: 500,
			Body:       "Internal server error",
		}, nil
	}

	// Parse and execute template
	tmpl, err := template.ParseFiles("templates/chat.html")
	if err != nil {
		return events.LambdaFunctionURLResponse{
			StatusCode: 500,
			Body:       "Template error",
		}, nil
	}

	data := PageData{Messages: session.Messages}

	var buf strings.Builder
	err = tmpl.Execute(&buf, data)
	if err != nil {
		return events.LambdaFunctionURLResponse{
			StatusCode: 500,
			Body:       "Template execution error",
		}, nil
	}

	headers := map[string]string{
		"Content-Type": "text/html; charset=utf-8",
	}

	// Set cookie if it's a new session
	if sessionID != session.SessionID {
		headers["Set-Cookie"] = fmt.Sprintf("session_id=%s; Path=/; Max-Age=604800; HttpOnly; SameSite=Strict", session.SessionID)
	}

	return events.LambdaFunctionURLResponse{
		StatusCode: 200,
		Headers:    headers,
		Body:       buf.String(),
	}, nil
}

// handleSendMessage processes a chat message
func handleSendMessage(ctx context.Context, event events.LambdaFunctionURLRequest) (events.LambdaFunctionURLResponse, error) {
	sessionID := extractCookieValue(event.Headers, "session_id")

	session, err := getOrCreateSession(ctx, sessionID)
	if err != nil {
		return events.LambdaFunctionURLResponse{
			StatusCode: 500,
			Body:       "Internal server error",
		}, nil
	}

	// Parse form data
	body := event.Body
	if event.IsBase64Encoded {
		decodedBody, err := base64.StdEncoding.DecodeString(body)
		if err != nil {
			log.Printf("Error decoding base64 body: %v", err)
			return events.LambdaFunctionURLResponse{
				StatusCode: 400,
				Body:       "Error decoding request body",
			}, nil
		}
		body = string(decodedBody)
	}

	values, err := url.ParseQuery(body)
	if err != nil {
		log.Printf("Error parsing form data: %v", err)
		return events.LambdaFunctionURLResponse{
			StatusCode: 400,
			Body:       "Invalid form data",
		}, nil
	}

	userMessage := strings.TrimSpace(values.Get("message"))
	if userMessage == "" {
		return events.LambdaFunctionURLResponse{
			StatusCode: 302,
			Headers:    map[string]string{"Location": "/"},
		}, nil
	}

	// Add user message
	session.Messages = append(session.Messages, Message{
		Content:   userMessage,
		IsUser:    true,
		Timestamp: time.Now(),
	})

	// Get bot response
	botResponse, err := callBedrockAgent(ctx, userMessage, session.BedrockID)
	if err != nil {
		log.Printf("Error calling Bedrock Agent: %v", err)
		botResponse = "I'm sorry, I encountered an error processing your message. Please try again."
	}

	// Add bot response
	session.Messages = append(session.Messages, Message{
		Content:   botResponse,
		IsUser:    false,
		Timestamp: time.Now(),
	})

	// Save session
	err = saveSessionToDynamoDB(ctx, session)
	if err != nil {
		log.Printf("Error saving session: %v", err)
	}

	headers := map[string]string{"Location": "/"}

	// Set cookie if it's a new session
	if sessionID != session.SessionID {
		headers["Set-Cookie"] = fmt.Sprintf("session_id=%s; Path=/; Max-Age=604800; HttpOnly; SameSite=Strict", session.SessionID)
	}

	return events.LambdaFunctionURLResponse{
		StatusCode: 302,
		Headers:    headers,
	}, nil
}

// handleClearSession clears the current session
func handleClearSession(ctx context.Context, event events.LambdaFunctionURLRequest) (events.LambdaFunctionURLResponse, error) {
	sessionID := extractCookieValue(event.Headers, "session_id")

	if sessionID != "" {
		err := deleteSessionFromDynamoDB(ctx, sessionID)
		if err != nil {
			log.Printf("Error deleting session: %v", err)
		}
	}

	return events.LambdaFunctionURLResponse{
		StatusCode: 302,
		Headers: map[string]string{
			"Location":   "/",
			"Set-Cookie": "session_id=; Path=/; Max-Age=-1; HttpOnly",
		},
	}, nil
}

// handleStatus provides basic status information
func handleStatus(ctx context.Context, event events.LambdaFunctionURLRequest) (events.LambdaFunctionURLResponse, error) {
	status := map[string]string{
		"status":  "ok",
		"service": "bedrock-chat-lambda",
	}

	body, _ := json.Marshal(status)

	return events.LambdaFunctionURLResponse{
		StatusCode: 200,
		Headers:    map[string]string{"Content-Type": "application/json"},
		Body:       string(body),
	}, nil
}

// handler is the main Lambda handler
func handler(ctx context.Context, event events.LambdaFunctionURLRequest) (events.LambdaFunctionURLResponse, error) {
	log.Printf("Request: %s %s", event.RequestContext.HTTP.Method, event.RawPath)

	switch {
	case event.RequestContext.HTTP.Method == "GET" && (event.RawPath == "/" || event.RawPath == ""):
		return handleChatPage(ctx, event)
	case event.RequestContext.HTTP.Method == "POST" && event.RawPath == "/send":
		return handleSendMessage(ctx, event)
	case event.RequestContext.HTTP.Method == "POST" && event.RawPath == "/clear":
		return handleClearSession(ctx, event)
	case event.RequestContext.HTTP.Method == "GET" && event.RawPath == "/status":
		return handleStatus(ctx, event)
	default:
		return events.LambdaFunctionURLResponse{
			StatusCode: 404,
			Body:       "Not Found",
		}, nil
	}
}

func main() {
	lambda.Start(handler)
}
