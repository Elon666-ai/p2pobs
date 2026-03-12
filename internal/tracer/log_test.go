package tracer

import (
	"fmt"
	"testing"
	"time"
)

func TestInitLog(t *testing.T) {
	t.Logf("%v %v %v",CONSOLE, LOCAL, REMOTE)
	InitLog(DEBUG, CONSOLE|LOCAL|REMOTE, "AAAAA", "10.66.73.155:5140")
	LogInfo(ID_APP, "hello world")
	LogError(ID_APP, "this is error")
	time.Sleep(time.Second*5)

	fmt.Println(ID_DB)
	fmt.Println( 17 << 3)
	fmt.Println(time.Now().UnixNano()/10e6, time.Now().Unix())

	a := make([]int, 10)
	fmt.Println(len(a), cap(a))

	var arr [10]byte
	str := "hellosd"
	copy(arr[:], str)
	fmt.Println(str)
	fmt.Println(arr, len(arr), cap(arr))

	for i := 0; i < 100000; i++{
		//time.Sleep(time.Second)
		LogDebug(ID_SYS, "this is a the %v", i)
		LogInfo(ID_ADMIN, "this is a the %v", i)
		LogCrit(ID_SEC, "this is a the %v", i)
		LogError(ID_DB, "this is a the %v", i)
		LogWarn(ID_USER, "this is a the %v", i)
		LogError(ID_GAME, "this is a the %v", i)
		LogError(ID_APP, "this is a the %v", i)
	}

	time.Sleep(time.Second * 1000)
}

func TestTime(t *testing.T){
	fmt.Println(time.Now().Unix()*1000)
	fmt.Println(time.Now().UnixNano()/10e5)
	fmt.Println(time.Now())

	a := make([]int, 0)
	for i := 0; i < 10; i++{
		a = append(a, i)
	}
	fmt.Println(a)
	a = append([]int{999}, a...)
	fmt.Println(a)
}