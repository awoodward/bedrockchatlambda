GOOS=linux GOARCH=amd64 go build -o bootstrap
#rm orbtraderlambda
#mv earningsflys orbtraderlambda
zip lambda.zip bootstrap templates/* static/*