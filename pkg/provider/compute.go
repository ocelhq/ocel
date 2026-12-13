package provider

type Compute string

const (
	Serverless Compute = "serverless"
	Container  Compute = "container"
)
