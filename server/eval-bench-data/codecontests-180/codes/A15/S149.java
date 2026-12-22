/* package codechef; // don't place package name! */

import java.util.*;
import java.lang.*;
import java.io.*;
import java.text.DecimalFormat;
import java.io.BufferedReader;
import java.io.IOException;
import java.io.InputStreamReader;
import java.util.Scanner;
import java.util.StringTokenizer;

/* Name of the class has to be "Main" only if the class is public. */
public class Main {
    // int aux[][];
    static class FastReader {
        BufferedReader br;
        StringTokenizer st;

        public FastReader() {
            br = new BufferedReader(new InputStreamReader(System.in));
        }

        String next() {
            while (st == null || !st.hasMoreElements()) {
                try {
                    st = new StringTokenizer(br.readLine());
                } catch (IOException e) {
                    e.printStackTrace();
                }
            }
            return st.nextToken();
        }

        int nextInt() {
            return Integer.parseInt(next());
        }

        long nextLong() {
            return Long.parseLong(next());
        }

        double nextDouble() {
            return Double.parseDouble(next());
        }

        String nextLine() {
            String str = "";
            try {
                str = br.readLine();
            } catch (IOException e) {
                e.printStackTrace();
            }
            return str;
        }
    }

    public static void main(String[] args) throws java.lang.Exception {
        // your code goes here
        FastReader sc = new FastReader();
        /*
         * 4 1 8 7 42
         */
        // System.out.println("Enter: ");
        //int t = sc.nextInt();
       // while (t-- > 0) {
        int t=sc.nextInt();    
        while(t-- > 0)
        {
            String s=sc.next();
            int[] arr=new int[26];

            for(int i=0;i<s.length();i++)
            {
                arr[s.charAt(i)-'a']++;
            }

            int red=0,green=0,count=0;

            for(int i=0;i<26;i++)
            {
                if(red==s.length()/2)
                    break;
                if(arr[i]>0)
                {
                    arr[i]--;
                    red++;
                }
            }
            for(int i=0;i<26;i++)
            {
                if(green==s.length()/2)
                    break;
                if(arr[i]>0)
                {
                    arr[i]--;
                    green++;
                }
            }
            count=Math.min(green,red);
            System.out.println(count);
        }
        //}
    }

}
