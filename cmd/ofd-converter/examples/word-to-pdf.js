(function () {
    var args = WScript.Arguments;
    if (args.length !== 2) {
        WScript.StdErr.WriteLine("Usage: cscript //nologo word-to-pdf.js input.docx output.pdf");
        WScript.Quit(2);
    }

    try {
        var word = new ActiveXObject("Word.Application");
        try {
            word.Visible = false;
            word.DisplayAlerts = 0;
            word.AutomationSecurity = 3; // msoAutomationSecurityForceDisable

            var document = word.Documents.Open(args.Item(0), false, true, false);
            try {
                document.ExportAsFixedFormat(args.Item(1), 17); // wdExportFormatPDF
            } finally {
                document.Close(0); // wdDoNotSaveChanges
            }
        } finally {
            word.Quit(0); // wdDoNotSaveChanges
        }
    } catch (error) {
        WScript.StdErr.WriteLine("Word export failed: " + (error.description || error.message));
        WScript.Quit(1);
    }
}());
