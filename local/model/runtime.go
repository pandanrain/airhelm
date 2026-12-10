package model

import "github.com/pandanrain/airhelm/proto"

func NormalizeEngine(engine string) string {
	return proto.NormalizeEngine(engine)
}

func ResolveEngine(taskID, engine string) string {
	return proto.ResolveEngine(taskID, engine)
}

func NormalizeRuntime(engine, modelName, effort string) (string, string) {
	return proto.NormalizeRuntime(engine, modelName, effort)
}

func AntigravityCLIModel(modelName, effort string) string {
	return proto.AntigravityCLIModel(modelName, effort)
}

func AntigravityCLIModelWithCatalog(modelName, effort string, catalog []proto.EngineModelOption) string {
	return proto.AntigravityCLIModelWithCatalog(modelName, effort, catalog)
}

func ResolveModelEffort(opt proto.EngineModelOption, requested string) string {
	return proto.ResolveModelEffort(opt, requested)
}
