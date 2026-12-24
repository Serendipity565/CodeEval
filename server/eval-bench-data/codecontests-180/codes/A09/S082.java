import javax.swing.plaf.IconUIResource;
import java.awt.*;
import java.util.*;

public class Main {
    static double dist(Point p, Point q) {
        return Math.abs(p.x - q.x) + Math.abs(p.y - q.y);
    }

    public static void main(String[] args) {
        Scanner in = new Scanner(System.in);
        int t = in.nextInt();
        for (int i = 0; i < t; i++) {
            String s = in.next();
            int res = 0;
            String str = "";
            for (int j = 0; j < s.length(); j++) {
                char sym = s.charAt(j);
                if(str.chars().filter(ch -> ch == sym).count()==0) {
                    str+=s.charAt(j);
                    long cnt = s.chars().filter(ch -> ch == sym).count();
                    if (cnt <= 2) {
                        res += cnt;
                    } else {
                        res += 2;
                    }
                }
            }
            System.out.println(res/2);
        }
    }
}