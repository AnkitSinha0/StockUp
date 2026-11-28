package indexfile

import "testing"

// Layouts copied from real niftyindices.com downloads (28 Nov 2026), CRLF line ends.
func TestParseBothKinds(t *testing.T) {
	pr := "\"Index Name\",\"Date\",\"Open\",\"High\",\"Low\",\"Close\"\r\n" +
		"\"NIFTY 50\",\"30 Dec 2005\",\"2823.95\",\"2845.55\",\"2812.75\",\"2836.55\"\r\n" +
		"\"NIFTY 50\",\"03 Jan 2005\",\"2080.00\",\"2118.60\",\"2080.00\",\"2115.00\""
	rows, bad, err := Parse([]byte(pr))
	if err != nil || len(bad) != 0 || len(rows) != 2 {
		t.Fatal(err, bad, rows)
	}
	if r := rows[1]; r.Series != Price || r.Date.String() != "2005-01-03" || r.Close != 2115 || r.Open != 2080 {
		t.Errorf("price row %+v", r)
	}
	tr := "\"IndexName\",\"Date\",\"Total Returns Index\",\"Net Total Return Index\"\r\n" +
		"\"NIFTY 50\",\"30 Dec 2005\",\"3353.37\",\"3340.97\"\r\n" +
		"\"NIFTY 50\",\"31 Feb 2005\",\"1\",\"1\"\r\n"
	rows, bad, err = Parse([]byte(tr))
	if err != nil || len(bad) != 1 || len(rows) != 2 {
		t.Fatal(err, bad, rows)
	}
	if rows[0].Series != TotalReturn || rows[0].Close != 3353.37 || rows[1].Series != NetTotalReturn || rows[1].Close != 3340.97 {
		t.Errorf("TRI rows %+v", rows)
	}
	if _, _, err := Parse([]byte("\"A\",\"B\"\r\n")); err == nil {
		t.Error("unknown file accepted")
	}
}
