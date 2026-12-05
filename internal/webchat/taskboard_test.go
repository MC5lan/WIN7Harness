//go:build windows

package webchat

import (
	"testing"

	"win7harness/internal/agent"
)

func TestTaskBoardView(t *testing.T) {
	b := &Backend{eng: &agent.Engine{}}
	b.eng.Board().SetTodos([]agent.TodoItem{
		{Text: "改代码", Status: "done"},
		{Text: "跑测试", Status: "doing"},
		{Text: "写总结", Status: "pending"},
	})
	board := b.taskBoard()
	if board["done"] != 1 || board["total"] != 3 {
		t.Fatalf("counts wrong: %+v", board)
	}
	todos := board["todos"].([]map[string]interface{})
	if len(todos) != 3 || todos[1]["text"] != "跑测试" {
		t.Fatalf("todos wrong: %+v", todos)
	}
}
