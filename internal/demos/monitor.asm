; THE MONITOR: the small program that is always there. It reads the
; keyboard, writes on the screen and draws. BASIC calls it, and so can
; you: CALL -936 clears the screen (that is $FC58, HOME).
;
; Written anew for Deeptronics. Only the addresses at which its services
; begin, and the cells they use in page 0, are those of the Apple II, so
; that programs and books of the time find them.

TOP    = $22          ; the first line of text (20 below a picture)
CH     = $24          ; the cursor: column
CV     = $25          ;             line
GBAS   = $26          ; address of a line of coarse graphics
BAS    = $28          ; address of the cursor's line
from   = $2A
to     = $2C
mask   = $2E
savex  = $34
savey  = $35
COLOR  = $30          ; the colour, in both halves of the byte
INVFLG = $32          ; $FF normal, $3F dark on light, $7F flashing
PROMPT = $33
CSW    = $36          ; where characters go: change it for a printer
KSW    = $38          ; where keys come from
RND    = $4E          ; counts while it waits for a key
LINE   = $200         ; the line typed
WARM   = $3F2         ; tells a reset from switching on

KBD    = $C000        ; a key, highest bit 1 while it is new
STROBE = $C010        ; touch it: key taken
SPKR   = $C030        ; touch it: the speaker's cone moves over
; touch one of a pair to throw a switch of the screen
GRAPH  = $C050
TEXT   = $C051
FULL   = $C052
MIXED  = $C053
PAGE1  = $C054
LORES  = $C056

BASIC  = $D000        ; cold start; $D003 keeps the program

; ---- coarse graphics: 40 x 48 blocks, two in one character's place
        .org $F800
PLOT:   LSR A         ; line A, column Y. Odd lines are the upper half
        TAX           ; of the byte: the carry tells
        LDA lineL,X
        STA GBAS
        LDA lineH,X
        STA GBAS+1
        LDA #$0F
        BCC plot1
        LDA #$F0
plot1:  STA mask
        LDA (GBAS),Y  ; change only that half
        EOR COLOR
        AND mask
        EOR (GBAS),Y
        STA (GBAS),Y
        RTS

        .org $F864
SETCOL: AND #$0F      ; colour A
        STA COLOR
        JMP setcol2

        .org $F871
SCRN:   LSR A         ; the colour at line A, column Y
        TAX
        LDA lineL,X
        STA GBAS
        LDA lineH,X
        STA GBAS+1
        LDA (GBAS),Y
        BCC scrn1
        LSR A
        LSR A
        LSR A
        LSR A
scrn1:  AND #$0F
        RTS

setcol2: ASL A
        ASL A
        ASL A
        ASL A
        ORA COLOR
        STA COLOR
        RTS

; the 24 lines of text are not in order in memory: see the note
lineL:  .byte $00,$80,$00,$80,$00,$80,$00,$80
        .byte $28,$A8,$28,$A8,$28,$A8,$28,$A8
        .byte $50,$D0,$50,$D0,$50,$D0,$50,$D0
lineH:  .byte $04,$04,$05,$05,$06,$06,$07,$07
        .byte $04,$04,$05,$05,$06,$06,$07,$07
        .byte $04,$04,$05,$05,$06,$06,$07,$07

; ---- switched on, or RESET
start:  CLD
        LDX #$FF
        TXS
        STX INVFLG
        LDA #<COUT1
        STA CSW
        LDA #>COUT1
        STA CSW+1
        LDA #<KEYIN
        STA KSW
        LDA #>KEYIN
        STA KSW+1
        LDA STROBE
        JSR SETTXT
        LDA WARM      ; two cells that chance would not fill like this
        CMP #$A5
        BNE cold
        LDA WARM+1
        CMP #$5A
        BNE cold
        JSR CROUT
        JMP BASIC+3
cold:   LDA #$A5
        STA WARM
        LDA #$5A
        STA WARM+1
        JSR HOME
        LDA #14
        STA CH
        LDX #0
title:  LDA name,X
        BEQ title1
        ORA #$80
        JSR COUT
        INX
        BNE title
title1: JSR BELL
        JMP BASIC
name:   .byte "DEEPTRONICS",13,0
ignore: RTI

        .org $FB39
SETTXT: JMP dotext    ; only text
        .org $FB40
SETGR:  JMP dogr      ; coarse graphics, four lines of text below

dotext: LDA TEXT
        LDA PAGE1
        LDA #0
        STA TOP
        LDA #23
        STA CV
        JMP VTAB

dogr:   LDA GRAPH
        LDA MIXED
        LDA PAGE1
        LDA LORES
        LDX #0        ; black
setgr1: JSR lineX
        LDY #39
        LDA #0
setgr2: STA (to),Y
        DEY
        BPL setgr2
        INX
        CPX #20
        BNE setgr1
        STX TOP
        JMP HOME

lineX:  LDA lineL,X
        STA to
        LDA lineH,X
        STA to+1
        RTS

        .org $FBDD
BELL:   LDY #200      ; 100 waves of a thousandth of a second
bell1:  LDX #98
bell2:  DEX
        BNE bell2
        LDA SPKR
        DEY
        BNE bell1
        RTS

        .org $FC22
VTAB:   LDX CV        ; the address of the cursor's line
        LDA lineL,X
        STA BAS
        LDA lineH,X
        STA BAS+1
        RTS

        .org $FC58
HOME:   LDX TOP       ; clear, cursor to the top
        STX CV
        LDA #0
        STA CH
home1:  JSR lineX
        JSR blank
        INX
        CPX #24
        BNE home1
        JMP VTAB

        .org $FC70
SCROLL: LDX TOP       ; every line takes the text of the next
scr1:   JSR lineX
        INX
        CPX #24
        BEQ blank     ; the last one is empty
        LDA lineL,X
        STA from
        LDA lineH,X
        STA from+1
        LDY #39
scr2:   LDA (from),Y
        STA (to),Y
        DEY
        BPL scr2
        BMI scr1
blank:  LDY #39
        LDA #$A0      ; a space
blank1: STA (to),Y
        DEY
        BPL blank1
        RTS

        .org $FD0C
RDKEY:  JMP (KSW)     ; a key into A, highest bit 1

        .org $FD1B
KEYIN:  STX savex
        STY savey
        LDA CH
        CMP #40
        BCC keyin1
        JSR newline
keyin1: LDY CH
        LDA (BAS),Y
        PHA
        AND #$3F      ; flash what is under the cursor
        ORA #$40
        STA (BAS),Y
keyin2: INC RND
        BNE keyin3
        INC RND+1
keyin3: LDA KBD
        BPL keyin2
        STA STROBE
        TAX
        PLA
        STA (BAS),Y
        TXA
        LDX savex
        LDY savey
        RTS

        .org $FD67
GETLNZ: JSR CROUT
GETLN:  LDA PROMPT
        JSR COUT
GETLN1: LDX #0        ; a line into $200, its length into X
get1:   JSR RDKEY
        CMP #$88      ; the arrow to the left
        BEQ rub
        CMP #$98      ; control X: forget it
        BEQ forget
        JMP get2

        .org $FD8E
CROUT:  LDA #$8D
        JMP COUT

get2:   CMP #$E0      ; only capitals
        BCC get3
        AND #$DF
get3:   STA LINE,X
        JSR COUT
        CMP #$8D
        BEQ got
        INX
        CPX #239
        BCC get1
        JSR BEEP
        DEX
        BNE get1
got:    RTS
rub:    CPX #0
        BEQ get1
        DEX
        JSR COUT
        JMP get1
forget: LDA #$DC      ; a backslash
        JSR COUT
        JSR CROUT
        JMP GETLN1

        .org $FDED
COUT:   JMP (CSW)     ; writes the character in A, keeps all registers
COUT1:  PHA
        STX savex
        STY savey
        JSR put
        LDX savex
        LDY savey
        PLA
        RTS

put:    CMP #$A0
        BCC control
        AND INVFLG
        PHA
        LDA CH        ; a full line goes on in the next one only when
        CMP #40       ; there is something to write
        BCC put1
        JSR newline
put1:   PLA
        LDY CH
        STA (BAS),Y
        INC CH
        RTS
control: CMP #$8D
        BEQ newline
        CMP #$8A
        BEQ down
        CMP #$87
        BEQ bell3
        CMP #$88
        BNE done
        LDA CH        ; one back, and wipe it out
        BNE back1
        LDA CV
        CMP TOP
        BEQ done
        DEC CV
        JSR VTAB
        LDA #40
        STA CH
back1:  DEC CH
        LDY CH
        LDA #$A0
        STA (BAS),Y
done:   RTS
bell3:  JMP BELL
BEEP:   LDA #$87
        JMP COUT
newline: LDA #0
        STA CH
down:   LDX CV
        INX
        CPX #24
        BCC down1
        JSR SCROLL
        LDX #23
down1:  STX CV
        JMP VTAB

        .org $FFFA
        .word ignore  ; NMI
        .word start   ; RESET
        .word ignore  ; IRQ
