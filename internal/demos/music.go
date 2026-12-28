package demos

import (
	"fmt"
	"math"
	"strings"
)

func init() { add("g1_synthesizer", synthesizer) }

// hertzPerStep: how much higher one step of the oscillator's number is.
// Chosen so that the notes from G3 to D5 land closest to whole numbers.
const hertzPerStep = 2.31

// pitchNumber gives the number for a note, in half tones from middle C.
func pitchNumber(half int) int {
	return int(math.Round(261.6256 * math.Pow(2, float64(half)/12) / hertzPerStep))
}

// The tune: 32 eighths, half tones from middle C ("." is silence).
const tune = "-3 . 4 -3 9 . 7 4  -5 . 2 -5 7 . 5 2  -4 . 3 -4 8 . 7 3  -5 2 5 7 . 11 9 7"

// The computer keyboard as a piano: two rows, the upper one the black keys.
const pianoKeys = "AWSEDFTGYHUJKOL"

func synthesizer(b *B) {
	b.note(`A SYNTHESIZER, DOWN TO THE LAST TRANSISTOR
Turn up your loudspeakers. It plays by itself; set "you play" to 1, click the keyboard and use the keys A S D F G H J K L (W E T Y U O are the black ones).

A tone is born rich and then carved, as a sculptor does it:
1  A number says which note.
2  The ladder turns the number into a voltage.
3  The oscillator turns the voltage into a sawtooth: bright and buzzing, all overtones at once.
4  The filter takes the high ones away. Its "sweep" opens it at each beginning and lets it close again: wow.
5  The envelope says how loud, from moment to moment. Without it, an organ; with it, something that is struck.

Turn "cutoff", "resonance", "sweep" and "decay" while it plays, and watch what the scope makes of it.

Zoom into any block. The multipliers in the filter can be opened too (⋯ → Look inside), and the ROM shows the tune as transistors. Then more has to be worked out and the sound may stutter: close them again to go on listening.`)

	tuneBox := b.group("the tune", "A music box: the clock is the crank, the counter the drum, and in the ROM are the pins. Each word is a note, 00 is silence.\n\nOpen the ROM's contents and write your own tune.", func() {
		clk := b.part("clock", "how fast", V{"hertz": 7, "duty": 0.1}, nil)
		c := b.part("counter", "which note", nil, S{"bits": "5"})
		var words []string
		for i, s := range strings.Fields(tune) {
			n := 0
			if s != "." {
				var half int
				fmt.Sscan(s, &half)
				n = pitchNumber(half)
			}
			words = append(words, fmt.Sprintf("%02X", n))
			if i%8 == 7 {
				words = append(words, "\n")
			}
		}
		rom := b.part("rom", "the notes", nil, S{"addr": "5", "bits": "8", "text": strings.TrimSpace(strings.ReplaceAll(strings.Join(words, " "), "\n ", "\n"))})
		no := b.gate("not", 1)
		b.tell(no, "The note changes when the clock rises, and is struck when it falls: by then the number is sure.")
		b.net(clk+".clk", c+".clk", no+".a")
		b.net(c+".q", rom+".addr")
		b.out("note", rom+".d")
		b.out("strike", no+".y")
	})
	kb := b.part("keyboard", "", nil, nil)
	keys := b.group("which key is which note?", "The keyboard sends a letter's code. The ROM is a table: at the place with that code is the number of its note. All other keys have 00, silence.", func() {
		var words strings.Builder
		for i, k := range []byte(pianoKeys) {
			fmt.Fprintf(&words, "@%02X %02X ; %c\n", k, pitchNumber(i), k)
		}
		rom := b.part("rom", "letter → note", nil, S{"addr": "7", "bits": "8", "text": strings.TrimSpace(words.String())})
		b.in("letter", rom+".addr")
		b.out("note", rom+".d")
	})
	who := b.group("who plays?", "Two sets of points: one for the number of the note, one for the strike. A note 00 is not struck.", func() {
		you := b.part("input", "you play", nil, nil)
		b.try("face", b.rt.SetOnCard(you, true))
		m := b.part("mux", "note", nil, S{"inputs": "2", "bits": "8"})
		s := b.part("mux", "strike", nil, S{"inputs": "2"})
		sp := b.part("split", "", nil, S{"bits": "8", "each": "1"})
		or, and := b.gate("or", 8), b.gate("and", 2)
		b.in("tune", m+".0")
		b.in("your note", m+".1")
		b.in("tune strikes", s+".0")
		b.in("you strike", s+".1")
		b.net(you+".y", m+".sel", s+".sel")
		b.net(m+".y", sp+".bus")
		for i := 0; i < 8; i++ {
			b.net(fmt.Sprint(sp, ".", i), or+"."+string(rune('a'+i)))
		}
		b.net(or+".y", and+".a")
		b.net(s+".y", and+".b")
		b.out("note", m+".y")
		b.out("strike", and+".y")
	})
	dac := b.group("number → voltage", "A ladder of resistors. Each bit pushes its 5 V in at its own rung, and every rung further down halves what comes from there: so the highest bit counts 128, the next 64 … the last 1. Two sizes of resistor are enough for that.\n\nThe op-amp passes the voltage on without loading the ladder.", func() {
		sp := b.part("split", "", nil, S{"bits": "8", "each": "1"})
		b.in("note", sp+".bus")
		end := b.r("end", 20e3)
		b.ground(end + ".b")
		rung := end + ".a"
		for i := 0; i < 8; i++ {
			r := b.r(fmt.Sprintf("counts %d", 1<<i), 20e3)
			b.net(fmt.Sprint(sp, ".", i), r+".a")
			if i > 0 {
				down := b.r("", 10e3)
				b.net(down+".a", rung)
				rung = down + ".b"
			}
			b.net(rung, r+".b")
		}
		a := b.amp()
		b.net(rung, a+".+")
		b.net(a+".out", a+".-")
		b.out("volts", a+".out")
	})
	const cOsc = 4.7e-9
	const trim = 0.9875                                       // tuned against the right pitch: emptying takes a moment too
	const rOsc = trim * 5 / (256 * 4.8 * hertzPerStep * cOsc) // f = volts / (R · C · 4.8 V)
	osc := b.group("oscillator", "The capacitor is a bucket and the voltage the tap: the higher, the faster it fills. At −5 V the comparator opens the switch, the bucket is empty at once, and it begins again. That is one swing, a few hundred of them a second.", func() {
		r, c := b.r("tuning", float32(rOsc)), b.c("bucket", cOsc)
		a := b.amp()
		cmp := b.part("comparator", "full?", V{"dead band": 4.8}, nil)
		b.tell(cmp, "Its wide dead band is the trick: it says \"full\" at −5 V and takes that back only at −0.2 V.")
		sw := b.part("analogswitch", "empties it", V{"ohms": 40}, nil)
		ref := b.part("supply", "", V{"volts": -2.6}, nil)
		b.in("volts", r+".a")
		b.net(r+".b", a+".-", c+".a", sw+".a")
		b.net(a+".out", c+".b", sw+".b", cmp+".-")
		b.net(ref+".+", cmp+".+")
		b.net(cmp+".out", sw+".on")
		b.ground(a + ".+")
		cc, rr := b.c("only the swings", 1e-6), b.r("", 100e3)
		b.net(a+".out", cc+".a")
		b.net(cc+".b", rr+".a")
		b.ground(rr + ".b")
		b.out("saw", cc+".b")
	})
	env := b.group("envelope", "What happens after the strike: the flip-flop remembers it, and the capacitor fills through \"attack\". When it reaches 8 V the comparator says enough, and it runs empty through \"decay\".", func() {
		ff := b.part("dff", "filling", nil, nil)
		one := b.part("input", "always 1", V{"value": 1}, nil)
		v := b.part("supply", "", V{"volts": 10}, nil)
		at := b.part("pot", "attack", V{"ohms": 100e3, "position": 0.03}, nil)
		sw := b.part("analogswitch", "fill", nil, nil)
		c := b.c("how loud", 470e-9)
		de := b.part("pot", "decay", V{"ohms": 2e6, "position": 0.25}, nil)
		stop := b.r("", 10e3)
		cmp := b.part("comparator", "full?", nil, nil)
		lim := b.part("supply", "", V{"volts": 8}, nil)
		a := b.amp()
		for _, p := range []string{at, de} {
			b.try("face", b.rt.SetOnCard(p, true))
		}
		b.in("strike", ff+".clk")
		b.net(one+".y", ff+".d")
		b.net(v+".+", at+".a")
		b.net(at+".tap", at+".b", sw+".a")
		b.net(ff+".q", sw+".on")
		b.net(sw+".b", c+".a", de+".a", a+".+")
		b.net(de+".tap", de+".b", stop+".a")
		b.net(a+".out", a+".-", cmp+".+")
		b.net(lim+".+", cmp+".-")
		b.net(cmp+".out", ff+".clr")
		b.ground(stop+".b", c+".b")
		b.out("loudness", a+".out")
	})
	const cFil = 2.2e-9
	fil := b.group("filter", "Two integrators in a ring, like the weight on a spring in circuit f1: it follows slow swings and is too heavy for fast ones. So the high overtones stay behind.\n\nThe multipliers make spring and weight adjustable by a voltage: up to about 7 000 swings a second at 10 V. \"resonance\" is the friction the other way round: little friction, and it sings along at its own pitch.", func() {
		sum, i1, i2, cv := b.amp(), b.amp(), b.amp(), b.amp()
		rin, rlp, rf := b.r("", 10e3), b.r("", 10e3), b.r("", 10e3)
		m1, m2 := b.part("multiplier", "", nil, nil), b.part("multiplier", "", nil, nil)
		r1, r2 := b.r("", 10e3), b.r("", 10e3)
		c1, c2 := b.c("", cFil), b.c("", cFil)
		q := b.part("pot", "resonance", V{"ohms": 20e3, "position": 0.85}, nil)
		stop := b.r("", 1e3)
		b.in("in", rin+".a")
		b.net(rin+".b", rlp+".b", rf+".a", sum+".-")
		b.net(sum+".out", rf+".b", m1+".X")
		b.net(m1+".out", r1+".a")
		b.net(r1+".b", c1+".a", i1+".-")
		b.net(i1+".out", c1+".b", m2+".X", q+".a")
		b.net(m2+".out", r2+".a")
		b.net(r2+".b", c2+".a", i2+".-")
		b.net(i2+".out", c2+".b", rlp+".a")
		b.net(q+".tap", sum+".+")
		b.net(q+".b", stop+".a")
		b.ground(stop+".b", i1+".+", i2+".+")
		// The voltage that sets it: cutoff + sweep · loudness.
		v := b.part("supply", "", V{"volts": 10}, nil)
		cut := b.part("pot", "cutoff", V{"ohms": 10e3, "position": 0.08}, nil)
		sweep := b.part("pot", "sweep", V{"ohms": 10e3, "position": 0.6}, nil)
		ra, rb, rc, rd := b.r("", 100e3), b.r("", 100e3), b.r("", 100e3), b.r("", 100e3)
		b.net(v+".+", cut+".b")
		b.net(cut+".tap", ra+".a")
		b.in("loudness", sweep+".b")
		b.net(sweep+".tap", rb+".a")
		b.net(ra+".b", rb+".b", cv+".+")
		b.net(cv+".-", rc+".a", rd+".a")
		b.net(cv+".out", rd+".b", m1+".Y", m2+".Y")
		b.ground(cut+".a", sweep+".a", rc+".b")
		for _, p := range []string{cut, q, sweep} {
			b.try("face", b.rt.SetOnCard(p, true))
		}
		b.out("out", i2+".out")
	})
	vca := b.group("loudness", "Tone × envelope: a multiplier is a volume knob that a voltage turns.", func() {
		m := b.part("multiplier", "", nil, nil)
		b.in("tone", m+".X")
		b.in("envelope", m+".Y")
		b.out("out", m+".out")
	})
	sp := b.part("speaker", "", V{"ohms": 1000, "volume": 0.12}, nil)
	sc := b.scope("A saw, B filtered, C envelope", 2e-3, 0)
	b.net(tuneBox+".note", who+".tune")
	b.net(tuneBox+".strike", who+".tune strikes")
	b.net(kb+".key", keys+".letter")
	b.net(keys+".note", who+".your note")
	b.net(kb+".new", who+".you strike")
	b.net(who+".note", dac+".note")
	b.net(who+".strike", env+".strike")
	b.net(dac+".volts", osc+".volts")
	b.net(osc+".saw", fil+".in", sc+".A")
	b.net(env+".loudness", fil+".loudness", vca+".envelope", sc+".C")
	b.net(fil+".out", vca+".tone", sc+".B")
	b.net(vca+".out", sp+".a")
	b.ground(sp + ".b")
}
