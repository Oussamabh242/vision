package ai

import (
	"fmt"

	mytools "github.com/Oussamabh242/vision/internal/ai/tools"
	"github.com/Oussamabh242/vision/internal/databases/manager"
	"github.com/tmc/langchaingo/agents"
	"github.com/tmc/langchaingo/llms/openai"
	"github.com/tmc/langchaingo/tools"
)

func ConnectToLLM(BASE_URL, API_KEY, API_VERSION, MODEL string) (*openai.LLM, error) {

	llm, err := openai.New(
		openai.WithToken(API_KEY),
		openai.WithBaseURL(BASE_URL),
		openai.WithAPIVersion(API_VERSION),
		openai.WithModel(MODEL),
		openai.WithAPIType(openai.APITypeAzure),
	)
	if err != nil {
		return nil, fmt.Errorf("failed to initialize llm: %w", err)
	}

	return llm, nil

}

func NewAgent(llm *openai.LLM, mgr *manager.Manager) *agents.Executor {
	agent := agents.NewOpenAIFunctionsAgent(
		llm,
		[]tools.Tool{
			mytools.NewSearchTablesTool(mgr),
			mytools.NewGetTableJSONSchemaTool(mgr),
			mytools.NewGetSampleDataTool(mgr),
		},
		agents.NewOpenAIOption().WithSystemMessage(SQLBuilderSystemPrompt),
	)
	return agents.NewExecutor(agent, agents.WithMaxIterations(50))
}
