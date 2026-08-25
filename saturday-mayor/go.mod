module saturday/saturday-mayor

go 1.26

require (
	saturday/llmcore v0.0.0-00010101000000-000000000000
	saturday/orchestrator v0.0.0-00010101000000-000000000000
)

require (
	saturday/inject v0.0.0-00010101000000-000000000000 // indirect
	saturday/settle v0.0.0-00010101000000-000000000000 // indirect
	saturday/stageclient v0.0.0-00010101000000-000000000000 // indirect
	saturday/watcherclient v0.0.0-00010101000000-000000000000 // indirect
)

replace (
	saturday/inject => ../inject
	saturday/llmcore => ../llmcore
	saturday/orchestrator => ../orchestrator
	saturday/settle => ../settle
	saturday/stageclient => ../stageclient
	saturday/watcherclient => ../watcherclient
)
