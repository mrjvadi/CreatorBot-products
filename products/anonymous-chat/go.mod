module github.com/mrjvadi/products/anonymous-chat

go 1.24.0

require github.com/mrjvadi/products/platformwiring v0.0.0

replace (
	github.com/mrjvadi/platform-contracts => ../../platform-contracts
	github.com/mrjvadi/platform-sdk-go => ../../platform-sdk-go
	github.com/mrjvadi/products/kit => ../kit
	github.com/mrjvadi/products/platformwiring => ../platformwiring
)
