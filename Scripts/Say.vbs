' Say.vbs
'
' Note: To use a 32-bit command prompt under 64-bit windows use: %windir%\SysWoW64\cmd.exe
' Why, well that way you can use 32-bit Voices, otherwise only 64-bit voices are available!
'
Option Explicit
Dim voice, T, X, Voice2Use, ToSpeak, colArgs, Volume, Rate

set voice = CreateObject("SAPI.SpVoice")
If voice Is Nothing Then
   WScript.Echo "Failed in Sapi.SpVoice!"
Else
   ToSpeak    = ""
   Voice2Use = ""
   Volume     = 100
   Rate       = 0

'   Wscript.Echo Wscript.Arguments.Count
'   For Each X In Wscript.Arguments
'      Wscript.Echo X
'   Next
   Set colArgs = WScript.Arguments.Named
   If colArgs.Exists("volume") Then  
      Volume = colArgs.Item("volume") 
   End If
   If colArgs.Exists("rate") Then  
      Rate = colArgs.Item("rate") 
   End If
   If colArgs.Exists("voice") Then  
      Voice2Use = colArgs.Item("voice") 
   End If
   If colArgs.Exists("speak") Then  
      ToSpeak = colArgs.Item("speak") 
   End If
      
   If Wscript.Arguments.Count = 1 AND ToSpeak = "" Then
      ToSpeak    =Wscript.Arguments(0)
   ElseIf Wscript.Arguments.Count = 2 AND Voice2Use = "" Then
      Voice2Use = Wscript.Arguments(0)
      ToSPeak   = Wscript.Arguments(1)
   ElseIf ToSpeak = "" Then
      Wscript.Echo " "
      Wscript.Echo "Help:"
      Wscript.Echo " "
      Wscript.Echo "There are two ways to call this script:"
      Wscript.Echo " "
      Wscript.Echo " With one or two arguments:"
      Wscript.Echo " "
      Wscript.Echo "  Argument 1 - The name of the TTS voice to use (optional)" 
      Wscript.Echo "  Argument 2 - The text to be spoken"
      Wscript.Echo " "
      Wscript.Echo " Using switches (switches override arguments):"
      Wscript.Echo " "
      Wscript.Echo "  /speak:'text to speak'"
      Wscript.Echo "  /voice:'name(description) of voice to use'"
      Wscript.Echo "  /volume:<value 0 - 100> volume level on which to speak text, default 100"
      Wscript.Echo "  /rate:<value -10 -  10> rate(speed) at which to speak the text, default 0"
      Wscript.Echo " "
      Wscript.Echo "Leaving off the voice to use will cause use of the default voice!"
      Wscript.Echo " "
      Wscript.Echo "Example:"
      Wscript.Echo "  <c,w>script Say.vbs 'VW Julie' 'Hello World'"
      Wscript.Echo " or"
      Wscript.Echo "  <c,w>script Say.vbs /voice:'VW Julie' /speak:'Hello World' /volume:50 /rate:3"
      Wscript.Echo " "
   End If 
'   Wscript.Echo ToSpeak
'   Wscript.Echo Voice2Use
'   Wscript.Echo Volume
'   Wscript.Echo Rate

   For Each T In voice.GetVoices
'      Wscript.Echo T.GetDescription
'      Set voice.Voice = T 
'      voice.Speak T.GetDescription
      If Voice2Use <> "" AND T.GetDescription = Voice2Use Then
         Set voice.Voice = T
'         voice.Speak T.GetDescription
      End If
   Next
   
   voice.Rate = Rate
   voice.Volume = Volume
   voice.Speak ToSpeak
   While Not voice.WaitUntilDone(0)
      WScript.Sleep 25
   Wend
End If
