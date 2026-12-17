import com.sun.star.uno.UnoRuntime;
import com.sun.star.uno.XComponentContext;
import com.sun.star.bridge.XUnoUrlResolver;
import com.sun.star.comp.helper.Bootstrap;
import com.sun.star.beans.PropertyValue;
import com.sun.star.frame.XComponentLoader;
import com.sun.star.frame.XStorable;
import com.sun.star.lang.XComponent;
import java.nio.file.Path;
import java.io.*;

class Worker {
    static PropertyValue prop(String name, Object value) {
        PropertyValue p = new PropertyValue();
        p.Name = name;
        p.Value = value;
        return p;
    }

    // One private UNO pipe and a fixed working directory per process.
    public static void main(String[] args) throws Exception {
        var local = Bootstrap.createInitialComponentContext(null);
        var resolver = UnoRuntime.queryInterface(XUnoUrlResolver.class,
            local.getServiceManager().createInstanceWithContext("com.sun.star.bridge.UnoUrlResolver", local));
        XComponentContext remote;
        for (;;) {
            try {
                remote = UnoRuntime.queryInterface(XComponentContext.class,
                    resolver.resolve("uno:pipe,name=" + args[0] + ";urp;StarOffice.ComponentContext"));
                break;
            } catch (com.sun.star.connection.NoConnectException e) {
                Thread.sleep(50);
            }
        }
        var desktop = UnoRuntime.queryInterface(XComponentLoader.class,
            remote.getServiceManager().createInstanceWithContext("com.sun.star.frame.Desktop", remote));
        var reader = new BufferedReader(new InputStreamReader(System.in));
        // Initialise Writer and the PDF export filter before advertising readiness.
        XComponent warm = desktop.loadComponentFromURL("private:factory/swriter", "_blank", 0,
            new PropertyValue[] {prop("Hidden", true)});
        try {
            UnoRuntime.queryInterface(XStorable.class, warm).storeToURL(Path.of("warm.pdf").toUri().toString(),
                new PropertyValue[] {prop("FilterName", "writer_pdf_Export")});
        } finally {
            warm.dispose();
        }
        System.out.println("ready");
        String line;
        while ((line = reader.readLine()) != null) {
            String inputName;
            if ("convert".equals(line) || "convert odt".equals(line)) {
                inputName = "input.odt";
            } else if ("convert docx".equals(line)) {
                inputName = "input.docx";
            } else {
                break;
            }
            XComponent doc = desktop.loadComponentFromURL(Path.of(inputName).toUri().toString(), "_blank", 0,
                new PropertyValue[] {prop("Hidden", true), prop("ReadOnly", true),
                    prop("MacroExecutionMode", com.sun.star.document.MacroExecMode.NEVER_EXECUTE),
                    prop("UpdateDocMode", com.sun.star.document.UpdateDocMode.NO_UPDATE)});
            if (doc == null) throw new IOException("Cannot open document");
            try {
                UnoRuntime.queryInterface(XStorable.class, doc).storeToURL(Path.of("output.pdf").toUri().toString(),
                    new PropertyValue[] {prop("FilterName", "writer_pdf_Export"), prop("Overwrite", true)});
            } finally {
                doc.dispose();
            }
            System.out.println("done");
        }
        System.exit(0);
    }
}
