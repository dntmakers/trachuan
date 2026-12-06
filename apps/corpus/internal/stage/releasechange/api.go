package releasechange

import "io"

type ChangeInputs struct {
	Current              string
	CurrentReader        io.ReaderAt
	CurrentSize          int64
	Predecessor          string
	PredecessorReader    io.ReaderAt
	PredecessorSize      int64
	Members              Members
	Bindings             ChangesBindings
	CheckCurrentBindings bool
}

func (in ChangeInputs) internal() changeInputs {
	return changeInputs{current: in.Current, currentReader: in.CurrentReader, currentSize: in.CurrentSize, predecessor: in.Predecessor, predecessorReader: in.PredecessorReader, predecessorSize: in.PredecessorSize, Members: in.Members, bindings: in.Bindings, checkCurrentBindings: in.CheckCurrentBindings}
}

func Generate(in ChangeInputs, emit func(any) error) error { return generate(in.internal(), emit) }

func WriteChanges(w io.Writer, in ChangeInputs) error { return writeChanges(w, in.internal()) }
