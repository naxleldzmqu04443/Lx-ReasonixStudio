package main

type statusIcon interface {
	setAttention(active bool, count int)
	close()
}
