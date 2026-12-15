' VB Script Document
option explicit

Dim dateTime, Years, Months, Days, Hrs, Mins, Secs

Set dateTime = CreateObject("WbemScripting.SWbemDateTime")    
'dateTime.SetVarDate (DateAdd("n",-40,now()))
dateTime.SetVarDate (now())
'wscript.echo Now() & " - " & dateTime.GetVarDate(false)
If Minute(dateTime.GetVarDate(false)) <= 5 Then dateTime.SetVarDate (DateAdd("h",-1,now()))
'wscript.echo Now() & " - " & dateTime.GetVarDate(false)
Years = Year(dateTime.GetVarDate(false))
Months = Month(dateTime.GetVarDate(false))
If Months < 10 then Months = "0" & Months
Days = Day(dateTime.GetVarDate(false))
If Days < 10 then Days = "0" & Days
Hrs = Hour(dateTime.GetVarDate(false))
If Hrs < 10 then Hrs = "0" & Hrs
Mins = Minute(dateTime.GetVarDate (false))
If Mins < 10 then Mins = "0" & Mins
Secs = Second(dateTime.GetVarDate (false))
If Secs < 10 then Secs = "0" & Secs

wscript.echo  Years & " " & Months & " " & Days & " "  & Hrs & " " & Mins & " " & Secs
